package v2

import (
	"bytes"
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/eni-chain/go-eni/app/upgrades"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type Swap struct {
	Token  string
	Target string
	Source string
}

const (
	MainnetUpgradeName = "v2-token-sweep-mainnet"
	MainnetChainID     = "ENI Mainnet"

	MainnetHeight int64 = 48044170
)

var MainnetSwaps = []Swap{
	{Token: "ROAM", Target: "0xF41CEfef1E03e943732c366CBd65ff43C26A704f", Source: "0x2c92672e4a985B8304296532ee853ff8D4D89534"},
	{Token: "BNB", Target: "0x55Baa1b7F195912687402DAF96eBF40792071F85", Source: "0xA74983645A33Caf0Ec7D4B13a4AD22a6f761d2A5"},
	{Token: "1Piece", Target: "0xF1698adD22f8948C14a31a4343fd3D28E318E0bd", Source: "0x7784612aE96959549C886fC77F4e0D4B674fF32A"},
}

type EVMCodeKeeper interface {
	GetCode(ctx sdk.Context, addr common.Address) []byte
	SetCode(ctx sdk.Context, addr common.Address, code []byte)
}

type Handler struct {
	name          string
	targetHeight  int64
	targetChainID string
	swaps         []Swap
	evmKeeper     EVMCodeKeeper
}

var _ upgrades.HardForkHandler = (*Handler)(nil)

func Enabled() bool {
	if MainnetHeight <= 0 || len(MainnetSwaps) == 0 {
		return false
	}
	for _, s := range MainnetSwaps {
		if !common.IsHexAddress(s.Target) || !common.IsHexAddress(s.Source) {
			return false
		}
	}
	return true
}

func NewMainnetHandler(evmKeeper EVMCodeKeeper) upgrades.HardForkHandler {
	return NewHandler(MainnetUpgradeName, MainnetChainID, MainnetHeight, MainnetSwaps, evmKeeper)
}

func NewHandler(name, chainID string, height int64, swaps []Swap, evmKeeper EVMCodeKeeper) *Handler {
	return &Handler{
		name:          name,
		targetHeight:  height,
		targetChainID: chainID,
		swaps:         swaps,
		evmKeeper:     evmKeeper,
	}
}

func (h *Handler) GetName() string          { return h.name }
func (h *Handler) GetTargetChainID() string { return h.targetChainID }
func (h *Handler) GetTargetHeight() int64   { return h.targetHeight }

func (h *Handler) ExecuteHandler(ctx sdk.Context) error {
	logger := ctx.Logger()
	logger.Info("========== HARD FORK BEGIN ==========")
	logger.Info(fmt.Sprintf("[HardFork] handler=%s chainID=%s height=%d swaps=%d",
		h.name, h.targetChainID, ctx.BlockHeight(), len(h.swaps)))

	done := 0
	for _, s := range h.swaps {
		ok, err := h.swap(ctx, s)
		if err != nil {
			return err
		}
		if ok {
			done++
		}
	}
	logger.Info(fmt.Sprintf("[HardFork] %d of %d swaps applied", done, len(h.swaps)))
	logger.Info("========== HARD FORK COMPLETE ==========")
	return nil
}

func (h *Handler) swap(ctx sdk.Context, s Swap) (bool, error) {
	logger := ctx.Logger()
	target := common.HexToAddress(s.Target)
	source := common.HexToAddress(s.Source)

	logger.Info(fmt.Sprintf("[HardFork] %s: target (code replaced) %s, source (code copied from) %s",
		s.Token, target.Hex(), source.Hex()))

	oldCode := h.evmKeeper.GetCode(ctx, target)
	newCode := h.evmKeeper.GetCode(ctx, source)
	logger.Info(fmt.Sprintf("[HardFork] %s: target current code: %d bytes, hash %s", s.Token, len(oldCode), crypto.Keccak256Hash(oldCode).Hex()))
	logger.Info(fmt.Sprintf("[HardFork] %s: source code: %d bytes, hash %s", s.Token, len(newCode), crypto.Keccak256Hash(newCode).Hex()))

	if len(newCode) == 0 {
		logger.Error(fmt.Sprintf("[HardFork] %s: SKIPPED: source contract %s has no bytecode; nothing changed", s.Token, source.Hex()))
		return false, nil
	}
	if len(oldCode) == 0 {
		logger.Error(fmt.Sprintf("[HardFork] %s: SKIPPED: target contract %s has no bytecode; nothing changed", s.Token, target.Hex()))
		return false, nil
	}

	h.evmKeeper.SetCode(ctx, target, newCode)

	if got := h.evmKeeper.GetCode(ctx, target); !bytes.Equal(got, newCode) {
		return false, fmt.Errorf("%s: bytecode verification failed for %s: wrote %d bytes, read back %d bytes",
			s.Token, target.Hex(), len(newCode), len(got))
	}
	logger.Info(fmt.Sprintf("[HardFork] %s: VERIFICATION PASSED: %s now has %d bytes, hash %s",
		s.Token, target.Hex(), len(newCode), crypto.Keccak256Hash(newCode).Hex()))
	return true, nil
}
