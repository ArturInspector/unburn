package swap

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	secpecdsa "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"golang.org/x/crypto/sha3"
)

const (
	// BaseMainnetChainID is Base L2 mainnet chain ID.
	BaseMainnetChainID uint64 = 8453
	// DefaultVaultAddress is the deterministic placeholder vault address until deployed on Base.
	DefaultVaultAddress = "0x0000000000000000000000000000000000004242"
)

// Voucher is an off-chain EIP-712 cumulative payment channel voucher verifiable by UnburnVault.sol.
type Voucher struct {
	Payer            string `json:"payer"`
	Provider         string `json:"provider"`
	CumulativeAmount uint64 `json:"cumulative_amount"` // USDC base units (1_000_000 = $1.00)
	Expiry           uint64 `json:"expiry"`
	ChainID          uint64 `json:"chain_id"`
	VaultAddress     string `json:"vault_address"`
	V                uint8  `json:"v"`
	R                string `json:"r"` // 0x-prefixed 32-byte hex
	S                string `json:"s"` // 0x-prefixed 32-byte hex
}

// Wallet holds the node's local secp256k1 private key (stored strictly at ~/.unburn/wallet.key).
type Wallet struct {
	priv    *secp256k1.PrivateKey
	Address string
}

// LoadOrCreateWallet loads or generates a local secp256k1 wallet inside dataDir with 0600 perms.
func LoadOrCreateWallet(dataDir string) (*Wallet, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dataDir, "wallet.key")
	raw, err := os.ReadFile(keyPath)
	if err == nil {
		b, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
		if decErr == nil && len(b) == 32 {
			priv := secp256k1.PrivKeyFromBytes(b)
			return &Wallet{priv: priv, Address: pubKeyToEthAddress(priv.PubKey())}, nil
		}
	}

	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(priv.Serialize())+"\n"), 0o600); err != nil {
		return nil, err
	}
	return &Wallet{priv: priv, Address: pubKeyToEthAddress(priv.PubKey())}, nil
}

// SignVoucher produces an EIP-712 signature matching UnburnVault.sol's ecrecover digest.
func (w *Wallet) SignVoucher(provider string, cumulativeAmount, expiry, chainID uint64, vaultAddr string) (Voucher, error) {
	if chainID == 0 {
		chainID = BaseMainnetChainID
	}
	if vaultAddr == "" {
		vaultAddr = DefaultVaultAddress
	}
	provider = normalizeAddress(provider)
	vaultAddr = normalizeAddress(vaultAddr)

	digest, err := VoucherDigest(chainID, vaultAddr, w.Address, provider, cumulativeAmount, expiry)
	if err != nil {
		return Voucher{}, err
	}

	// SignCompact with isCompressedKey=false returns [27+recID, R(32), S(32)] — exact Ethereum v/r/s layout!
	compact := secpecdsa.SignCompact(w.priv, digest, false)
	if len(compact) != 65 {
		return Voucher{}, errors.New("unexpected compact signature length")
	}
	return Voucher{
		Payer:            w.Address,
		Provider:         provider,
		CumulativeAmount: cumulativeAmount,
		Expiry:           expiry,
		ChainID:          chainID,
		VaultAddress:     vaultAddr,
		V:                compact[0],
		R:                "0x" + hex.EncodeToString(compact[1:33]),
		S:                "0x" + hex.EncodeToString(compact[33:65]),
	}, nil
}

// VerifyVoucher cryptographically recovers the EIP-712 signer and validates expiry & payer match.
func VerifyVoucher(v Voucher, now time.Time) (string, error) {
	if now.IsZero() {
		now = time.Now()
	}
	if uint64(now.Unix()) > v.Expiry {
		return "", errors.New("voucher expired")
	}
	if v.V != 27 && v.V != 28 {
		return "", fmt.Errorf("invalid v value: %d", v.V)
	}
	rBytes, err := hexTo32(v.R)
	if err != nil {
		return "", fmt.Errorf("invalid r: %w", err)
	}
	sBytes, err := hexTo32(v.S)
	if err != nil {
		return "", fmt.Errorf("invalid s: %w", err)
	}

	digest, err := VoucherDigest(v.ChainID, v.VaultAddress, v.Payer, v.Provider, v.CumulativeAmount, v.Expiry)
	if err != nil {
		return "", err
	}

	compact := make([]byte, 65)
	compact[0] = v.V
	copy(compact[1:33], rBytes)
	copy(compact[33:65], sBytes)

	pub, _, err := secpecdsa.RecoverCompact(compact, digest)
	if err != nil {
		return "", fmt.Errorf("ecrecover failed: %w", err)
	}
	recovered := pubKeyToEthAddress(pub)
	if !strings.EqualFold(recovered, normalizeAddress(v.Payer)) {
		return "", fmt.Errorf("signer mismatch: recovered %s, expected %s", recovered, v.Payer)
	}
	return recovered, nil
}

// VoucherDigest computes the exact EIP-712 digest expected by contracts/UnburnVault.sol.
func VoucherDigest(chainID uint64, vaultAddr, payer, provider string, cumulativeAmount, expiry uint64) ([]byte, error) {
	domainTypeHash := keccak256([]byte("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"))
	nameHash := keccak256([]byte("UnburnVault"))
	versionHash := keccak256([]byte("1"))
	vaultWord, err := abiAddress(vaultAddr)
	if err != nil {
		return nil, fmt.Errorf("vault address: %w", err)
	}

	domainSep := keccak256(
		domainTypeHash,
		nameHash,
		versionHash,
		abiUint256(chainID),
		vaultWord,
	)

	voucherTypeHash := keccak256([]byte("Voucher(address payer,address provider,uint256 cumulativeAmount,uint256 expiry)"))
	payerWord, err := abiAddress(payer)
	if err != nil {
		return nil, fmt.Errorf("payer address: %w", err)
	}
	providerWord, err := abiAddress(provider)
	if err != nil {
		return nil, fmt.Errorf("provider address: %w", err)
	}

	structHash := keccak256(
		voucherTypeHash,
		payerWord,
		providerWord,
		abiUint256(cumulativeAmount),
		abiUint256(expiry),
	)

	return keccak256([]byte{0x19, 0x01}, domainSep, structHash), nil
}

func pubKeyToEthAddress(pub *secp256k1.PublicKey) string {
	uncompressed := pub.SerializeUncompressed() // 65 bytes: 0x04 || X(32) || Y(32)
	h := keccak256(uncompressed[1:])
	return "0x" + hex.EncodeToString(h[12:])
}

func keccak256(chunks ...[]byte) []byte {
	h := sha3.NewLegacyKeccak256()
	for _, c := range chunks {
		_, _ = h.Write(c)
	}
	return h.Sum(nil)
}

func abiUint256(v uint64) []byte {
	w := make([]byte, 32)
	binary.BigEndian.PutUint64(w[24:], v)
	return w
}

func abiAddress(addr string) ([]byte, error) {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(addr)), "0x")
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != 20 {
		return nil, errors.New("must be 20-byte hex address")
	}
	w := make([]byte, 32)
	copy(w[12:], b)
	return w, nil
}

func hexTo32(s string) ([]byte, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(s), "0x")
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != 32 {
		return nil, errors.New("must be 32-byte hex")
	}
	return b, nil
}

func normalizeAddress(addr string) string {
	s := strings.ToLower(strings.TrimSpace(addr))
	if !strings.HasPrefix(s, "0x") {
		s = "0x" + s
	}
	return s
}
