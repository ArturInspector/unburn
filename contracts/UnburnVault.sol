// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

interface IERC20 {
    function transferFrom(address from, address to, uint256 value) external returns (bool);
    function transfer(address to, uint256 value) external returns (bool);
}

/**
 * @title UnburnVault
 * @notice Minimalist non-custodial L2 clearing ledger for Unburn P2P AI API credit swaps.
 *
 * How it works:
 *  - Peers exchange API calls off-chain at 0 gas by signing monotonic EIP-712 cumulative vouchers.
 *  - A provider settles hundreds of micro-requests in a single L2 call by submitting only the latest voucher.
 *  - Earned balances stay inside the vault and can immediately pay any other provider in the network.
 */
contract UnburnVault {
    IERC20 public immutable usdc;
    address public immutable treasury;
    uint16 public immutable feeBps; // e.g. 100 = 1.00% (max 300 = 3.00%)

    bytes32 public immutable DOMAIN_SEPARATOR;
    bytes32 public constant VOUCHER_TYPEHASH = keccak256(
        "Voucher(address payer,address provider,uint256 cumulativeAmount,uint256 expiry)"
    );

    // Clearing balance in USDC base units (6 decimals: 1_000_000 = $1.00)
    mapping(address => uint256) public balances;
    // Optional provider anti-cheat stake
    mapping(address => uint256) public providerStake;
    // Cumulative amount already settled on-chain for (payer => provider)
    mapping(address => mapping(address => uint256)) public channelSettled;

    struct Settlement {
        address payer;
        uint256 cumulativeAmount;
        uint256 expiry;
        uint8 v;
        bytes32 r;
        bytes32 s;
    }

    event Deposited(address indexed account, uint256 amount);
    event Withdrawn(address indexed account, uint256 amount);
    event Staked(address indexed provider, uint256 amount);
    event ChannelSettled(
        address indexed payer,
        address indexed provider,
        uint256 deltaPaid,
        uint256 feePaid,
        uint256 newCumulative
    );

    error ZeroAmount();
    error ExpiredVoucher();
    error InvalidSignature();
    error NothingToSettle();
    error InsufficientBalance();
    error TransferFailed();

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

    function deposit(uint256 amount) external {
        if (amount == 0) revert ZeroAmount();
        if (!usdc.transferFrom(msg.sender, address(this), amount)) revert TransferFailed();
        balances[msg.sender] += amount;
        emit Deposited(msg.sender, amount);
    }

    function withdraw(uint256 amount) external {
        if (amount == 0) revert ZeroAmount();
        if (balances[msg.sender] < amount) revert InsufficientBalance();
        balances[msg.sender] -= amount;
        if (!usdc.transfer(msg.sender, amount)) revert TransferFailed();
        emit Withdrawn(msg.sender, amount);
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

    function settle(
        address payer,
        uint256 cumulativeAmount,
        uint256 expiry,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) public {
        if (block.timestamp > expiry) revert ExpiredVoucher();

        bytes32 digest = voucherDigest(payer, msg.sender, cumulativeAmount, expiry);
        address recovered = ecrecover(digest, v, r, s);
        if (recovered == address(0) || recovered != payer) revert InvalidSignature();

        uint256 alreadySettled = channelSettled[payer][msg.sender];
        if (cumulativeAmount <= alreadySettled) revert NothingToSettle();

        uint256 delta = cumulativeAmount - alreadySettled;
        uint256 avail = balances[payer];
        if (avail == 0) revert InsufficientBalance();
        // Partial settlement allowed if payer's remaining deposit is smaller than cumulative delta
        uint256 paid = delta > avail ? avail : delta;

        channelSettled[payer][msg.sender] = alreadySettled + paid;
        balances[payer] = avail - paid;

        uint256 fee = (paid * feeBps) / 10_000;
        uint256 netToProvider = paid - fee;

        balances[msg.sender] += netToProvider;
        if (fee > 0) {
            balances[treasury] += fee;
        }

        emit ChannelSettled(payer, msg.sender, netToProvider, fee, alreadySettled + paid);
    }

    function batchSettle(Settlement[] calldata items) external {
        for (uint256 i = 0; i < items.length; i++) {
            Settlement calldata it = items[i];
            settle(it.payer, it.cumulativeAmount, it.expiry, it.v, it.r, it.s);
        }
    }
}
