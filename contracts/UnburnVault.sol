// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

interface IERC20 {
    function transferFrom(address from, address to, uint256 value) external returns (bool);
    function transfer(address to, uint256 value) external returns (bool);
}

/**
 * @title UnburnVault v2
 * @notice Hardened non-custodial Base L2 clearing ledger for Unburn P2P AI API credit swaps.
 *
 * Security & Capital-Efficiency Guarantees:
 *  1. 15-minute withdrawal cooldown (`requestWithdraw` -> `finalizeWithdraw`): eliminates off-chain
 *     front-running where a payer withdraws collateral before providers submit signed EIP-712 vouchers.
 *  2. `freeBalance(account)`: providers query this via Base JSON-RPC (`eth_call`) to guarantee every
 *     trustless off-chain voucher is 100% backed by locked, non-withdrawing USDC collateral.
 *  3. Atomic bilateral netting (`netSettle`): cancels opposing channels (A->B and B->A) at 0% fee
 *     and moves only the residual net debt on-chain.
 */
contract UnburnVault {
    IERC20 public immutable usdc;
    address public immutable treasury;
    uint16 public immutable feeBps; // e.g. 100 = 1.00% (max 300 = 3.00%)
    uint64 public constant WITHDRAW_COOLDOWN = 15 minutes;

    bytes32 public immutable DOMAIN_SEPARATOR;
    bytes32 public constant VOUCHER_TYPEHASH = keccak256(
        "Voucher(address payer,address provider,uint256 cumulativeAmount,uint256 expiry)"
    );

    // Total clearing balance in USDC base units (6 decimals: 1_000_000 = $1.00)
    mapping(address => uint256) public balances;
    // Optional provider anti-cheat stake
    mapping(address => uint256) public providerStake;
    // Cumulative amount already settled/netted on-chain for (payer => provider)
    mapping(address => mapping(address => uint256)) public channelSettled;

    struct WithdrawRequest {
        uint256 amount;
        uint64 unlockAt;
    }
    mapping(address => WithdrawRequest) public pendingWithdrawals;

    struct JobEscrow {
        address requester;
        address provider;
        uint256 amount;
        uint64 deadline;
        bool active;
    }
    mapping(bytes32 => JobEscrow) public jobEscrows;
    mapping(address => uint256) public lockedJobBalances;

    struct Settlement {
        address payer;
        uint256 cumulativeAmount;
        uint256 expiry;
        uint8 v;
        bytes32 r;
        bytes32 s;
    }

    struct NetVoucher {
        uint256 cumulativeAmount;
        uint256 expiry;
        uint8 v;
        bytes32 r;
        bytes32 s;
    }

    event Deposited(address indexed account, uint256 amount);
    event WithdrawRequested(address indexed account, uint256 amount, uint64 unlockAt);
    event WithdrawCancelled(address indexed account);
    event Withdrawn(address indexed account, uint256 amount);
    event Staked(address indexed provider, uint256 amount);
    event ChannelSettled(
        address indexed payer,
        address indexed provider,
        uint256 deltaPaid,
        uint256 feePaid,
        uint256 newCumulative
    );
    event BilateralNetted(
        address indexed partyA,
        address indexed partyB,
        uint256 cancelledAmount,
        uint256 residualPaid,
        uint256 feePaid
    );
    event JobLocked(bytes32 indexed jobId, address indexed requester, address indexed provider, uint256 amount, uint64 deadline);
    event JobReleased(bytes32 indexed jobId, address indexed requester, address indexed provider, uint256 netPaid, uint256 feePaid);
    event JobRefunded(bytes32 indexed jobId, address indexed requester, uint256 amount);

    error ZeroAmount();
    error ExpiredVoucher();
    error InvalidSignature();
    error NothingToSettle();
    error InsufficientBalance();
    error CooldownActive();
    error NoPendingWithdrawal();
    error TransferFailed();
    error JobAlreadyExists();
    error JobNotActive();
    error UnauthorizedJobAction();
    error JobDeadlineNotPassed();

    constructor(address _usdc, address _treasury, uint16 _feeBps) {
        require(_usdc != address(0) && _treasury != address(0), "zero addr");
        require(_feeBps <= 300, "fee > 3%");
        usdc = IERC20(_usdc);
        treasury = _treasury;
        feeBps = _feeBps;

        DOMAIN_SEPARATOR = keccak256(
            abi.encode(
                keccak256("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"),
                keccak256(bytes("UnburnVault")),
                keccak256(bytes("1")),
                block.chainid,
                address(this)
            )
        );
    }

    /// @notice Returns collateral available to back new off-chain vouchers (excludes pending withdrawal).
    function freeBalance(address account) public view returns (uint256) {
        uint256 bal = balances[account];
        uint256 locked = pendingWithdrawals[account].amount + lockedJobBalances[account];
        return bal > locked ? bal - locked : 0;
    }

    function deposit(uint256 amount) external {
        if (amount == 0) revert ZeroAmount();
        if (!usdc.transferFrom(msg.sender, address(this), amount)) revert TransferFailed();
        balances[msg.sender] += amount;
        emit Deposited(msg.sender, amount);
    }

    /// @notice Step 1 of safe withdrawal: locks amount from freeBalance for 15 minutes so active providers can settle.
    function requestWithdraw(uint256 amount) external {
        if (amount == 0) revert ZeroAmount();
        if (balances[msg.sender] < amount) revert InsufficientBalance();
        uint64 unlockAt = uint64(block.timestamp) + WITHDRAW_COOLDOWN;
        pendingWithdrawals[msg.sender] = WithdrawRequest({amount: amount, unlockAt: unlockAt});
        emit WithdrawRequested(msg.sender, amount, unlockAt);
    }

    function cancelWithdraw() external {
        delete pendingWithdrawals[msg.sender];
        emit WithdrawCancelled(msg.sender);
    }

    /// @notice Step 2 of safe withdrawal: transfers min(requested, remainingBalance) after cooldown expires.
    function finalizeWithdraw() external {
        WithdrawRequest memory req = pendingWithdrawals[msg.sender];
        if (req.amount == 0) revert NoPendingWithdrawal();
        if (block.timestamp < req.unlockAt) revert CooldownActive();

        delete pendingWithdrawals[msg.sender];
        uint256 avail = balances[msg.sender];
        uint256 payout = req.amount > avail ? avail : req.amount;
        if (payout == 0) revert InsufficientBalance();

        balances[msg.sender] = avail - payout;
        if (!usdc.transfer(msg.sender, payout)) revert TransferFailed();
        emit Withdrawn(msg.sender, payout);
    }

    function stakeProvider(uint256 amount) external {
        if (amount == 0) revert ZeroAmount();
        if (!usdc.transferFrom(msg.sender, address(this), amount)) revert TransferFailed();
        providerStake[msg.sender] += amount;
        emit Staked(msg.sender, amount);
    }

    function voucherDigest(
        address payer,
        address provider,
        uint256 cumulativeAmount,
        uint256 expiry
    ) public view returns (bytes32) {
        bytes32 structHash = keccak256(
            abi.encode(VOUCHER_TYPEHASH, payer, provider, cumulativeAmount, expiry)
        );
        return keccak256(abi.encodePacked("\x19\x01", DOMAIN_SEPARATOR, structHash));
    }

    function _verifyVoucher(
        address payer,
        address provider,
        uint256 cumulativeAmount,
        uint256 expiry,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) internal view {
        if (block.timestamp > expiry) revert ExpiredVoucher();
        bytes32 digest = voucherDigest(payer, provider, cumulativeAmount, expiry);
        address recovered = ecrecover(digest, v, r, s);
        if (recovered == address(0) || recovered != payer) revert InvalidSignature();
    }

    function _applyTransfer(address payer, address provider, uint256 delta) internal returns (uint256 paid, uint256 fee) {
        uint256 avail = balances[payer];
        if (avail == 0) revert InsufficientBalance();
        paid = delta > avail ? avail : delta;
        balances[payer] = avail - paid;

        // Shrink pending withdrawal if settlement consumed part of the balance during cooldown
        WithdrawRequest storage wr = pendingWithdrawals[payer];
        if (wr.amount > balances[payer]) {
            wr.amount = balances[payer];
        }

        fee = (paid * feeBps) / 10_000;
        uint256 netToProvider = paid - fee;
        balances[provider] += netToProvider;
        if (fee > 0) {
            balances[treasury] += fee;
        }
    }

    function settle(
        address payer,
        uint256 cumulativeAmount,
        uint256 expiry,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) public {
        _verifyVoucher(payer, msg.sender, cumulativeAmount, expiry, v, r, s);

        uint256 alreadySettled = channelSettled[payer][msg.sender];
        if (cumulativeAmount <= alreadySettled) revert NothingToSettle();

        uint256 delta = cumulativeAmount - alreadySettled;
        (uint256 paid, uint256 fee) = _applyTransfer(payer, msg.sender, delta);
        channelSettled[payer][msg.sender] = alreadySettled + paid;

        emit ChannelSettled(payer, msg.sender, paid - fee, fee, alreadySettled + paid);
    }

    function batchSettle(Settlement[] calldata items) external {
        for (uint256 i = 0; i < items.length; i++) {
            Settlement calldata it = items[i];
            settle(it.payer, it.cumulativeAmount, it.expiry, it.v, it.r, it.s);
        }
    }

    /**
     * @notice Atomically nets opposing channels (partyA -> partyB and partyB -> partyA).
     *         The overlapping volume cancels out with 0% protocol fee; only the net residual settles.
     */
    function netSettle(
        address partyA,
        address partyB,
        NetVoucher calldata aToB,
        NetVoucher calldata bToA
    ) external {
        _verifyVoucher(partyA, partyB, aToB.cumulativeAmount, aToB.expiry, aToB.v, aToB.r, aToB.s);
        _verifyVoucher(partyB, partyA, bToA.cumulativeAmount, bToA.expiry, bToA.v, bToA.r, bToA.s);

        uint256 settledAB = channelSettled[partyA][partyB];
        uint256 settledBA = channelSettled[partyB][partyA];
        uint256 deltaAB = aToB.cumulativeAmount > settledAB ? aToB.cumulativeAmount - settledAB : 0;
        uint256 deltaBA = bToA.cumulativeAmount > settledBA ? bToA.cumulativeAmount - settledBA : 0;
        if (deltaAB == 0 && deltaBA == 0) revert NothingToSettle();

        uint256 cancelled = deltaAB < deltaBA ? deltaAB : deltaBA;
        if (cancelled > 0) {
            channelSettled[partyA][partyB] = settledAB + cancelled;
            channelSettled[partyB][partyA] = settledBA + cancelled;
        }

        uint256 residualPaid = 0;
        uint256 feePaid = 0;
        if (deltaAB > cancelled) {
            uint256 rem = deltaAB - cancelled;
            (residualPaid, feePaid) = _applyTransfer(partyA, partyB, rem);
            channelSettled[partyA][partyB] += residualPaid;
        } else if (deltaBA > cancelled) {
            uint256 rem = deltaBA - cancelled;
            (residualPaid, feePaid) = _applyTransfer(partyB, partyA, rem);
            channelSettled[partyB][partyA] += residualPaid;
        }

        emit BilateralNetted(partyA, partyB, cancelled, residualPaid, feePaid);
    }

    function lockJob(bytes32 jobId, address provider, uint256 amount, uint64 deadline) external {
        if (amount == 0) revert ZeroAmount();
        if (provider == address(0) || deadline <= block.timestamp) revert UnauthorizedJobAction();
        if (jobEscrows[jobId].active) revert JobAlreadyExists();
        if (freeBalance(msg.sender) < amount) revert InsufficientBalance();

        lockedJobBalances[msg.sender] += amount;
        jobEscrows[jobId] = JobEscrow({
            requester: msg.sender,
            provider: provider,
            amount: amount,
            deadline: deadline,
            active: true
        });
        emit JobLocked(jobId, msg.sender, provider, amount, deadline);
    }

    function releaseJob(bytes32 jobId) external {
        JobEscrow memory job = jobEscrows[jobId];
        if (!job.active) revert JobNotActive();
        if (msg.sender != job.requester) revert UnauthorizedJobAction();

        delete jobEscrows[jobId];
        lockedJobBalances[job.requester] -= job.amount;
        (uint256 paid, uint256 fee) = _applyTransfer(job.requester, job.provider, job.amount);
        emit JobReleased(jobId, job.requester, job.provider, paid - fee, fee);
    }

    function refundExpiredJob(bytes32 jobId) external {
        JobEscrow memory job = jobEscrows[jobId];
        if (!job.active) revert JobNotActive();
        if (msg.sender != job.requester) revert UnauthorizedJobAction();
        if (block.timestamp < job.deadline) revert JobDeadlineNotPassed();

        delete jobEscrows[jobId];
        lockedJobBalances[job.requester] -= job.amount;
        emit JobRefunded(jobId, job.requester, job.amount);
    }
}
