package v2_test

import (
	"testing"

	"cosmossdk.io/log"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/eni-chain/go-eni/app/upgrades"
	v2 "github.com/eni-chain/go-eni/app/upgrades/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

type mockKeeper struct{ codes map[common.Address][]byte }

func newMock() *mockKeeper { return &mockKeeper{codes: map[common.Address][]byte{}} }
func (m *mockKeeper) GetCode(_ sdk.Context, a common.Address) []byte {
	return m.codes[a]
}
func (m *mockKeeper) SetCode(_ sdk.Context, a common.Address, c []byte) { m.codes[a] = c }

const (
	testHeight  int64 = 100
	testTarget        = "0x00000000000000000000000000000000000000A1"
	testSource        = "0x00000000000000000000000000000000000000B2"
	testTarget2       = "0x00000000000000000000000000000000000000A3"
	testSource2       = "0x00000000000000000000000000000000000000B4"
)

func ctxAt(chainID string, h int64) sdk.Context {
	return sdk.NewContext(nil, cmtproto.Header{ChainID: chainID, Height: h}, false, log.NewNopLogger())
}

func newTestHandler(m *mockKeeper) *v2.Handler {
	return v2.NewHandler("test", v2.MainnetChainID, testHeight,
		[]v2.Swap{{Token: "T1", Target: testTarget, Source: testSource}}, m)
}

func newTwoSwapHandler(m *mockKeeper) *v2.Handler {
	return v2.NewHandler("test2", v2.MainnetChainID, testHeight, []v2.Swap{
		{Token: "T1", Target: testTarget, Source: testSource},
		{Token: "T2", Target: testTarget2, Source: testSource2},
	}, m)
}

func TestTwoSwaps_BothApplied(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testTarget)] = []byte("original-1")
	m.codes[common.HexToAddress(testSource)] = []byte("patched-1")
	m.codes[common.HexToAddress(testTarget2)] = []byte("original-2")
	m.codes[common.HexToAddress(testSource2)] = []byte("patched-2")
	require.NoError(t, newTwoSwapHandler(m).ExecuteHandler(ctxAt(v2.MainnetChainID, testHeight)))
	require.Equal(t, []byte("patched-1"), m.codes[common.HexToAddress(testTarget)])
	require.Equal(t, []byte("patched-2"), m.codes[common.HexToAddress(testTarget2)])
}

func TestTwoSwaps_OneSourceMissing_OtherStillApplied(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testTarget)] = []byte("original-1")
	m.codes[common.HexToAddress(testTarget2)] = []byte("original-2")
	m.codes[common.HexToAddress(testSource2)] = []byte("patched-2")
	require.NoError(t, newTwoSwapHandler(m).ExecuteHandler(ctxAt(v2.MainnetChainID, testHeight)))
	require.Equal(t, []byte("original-1"), m.codes[common.HexToAddress(testTarget)])
	require.Equal(t, []byte("patched-2"), m.codes[common.HexToAddress(testTarget2)])
}

func TestSwap_Success(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testTarget)] = []byte("original")
	m.codes[common.HexToAddress(testSource)] = []byte("patched-code")
	other := common.HexToAddress("0xC3")
	m.codes[other] = []byte("unrelated")

	require.NoError(t, newTestHandler(m).ExecuteHandler(ctxAt(v2.MainnetChainID, testHeight)))
	require.Equal(t, []byte("patched-code"), m.codes[common.HexToAddress(testTarget)])
	require.Equal(t, []byte("patched-code"), m.codes[common.HexToAddress(testSource)])
	require.Equal(t, []byte("unrelated"), m.codes[other])
}

func TestSwap_SourceMissing_NoChangeNoError(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testTarget)] = []byte("original")
	require.NoError(t, newTestHandler(m).ExecuteHandler(ctxAt(v2.MainnetChainID, testHeight)))
	require.Equal(t, []byte("original"), m.codes[common.HexToAddress(testTarget)])
}

func TestSwap_TargetMissing_NoChangeNoError(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testSource)] = []byte("patched-code")
	require.NoError(t, newTestHandler(m).ExecuteHandler(ctxAt(v2.MainnetChainID, testHeight)))
	require.Empty(t, m.codes[common.HexToAddress(testTarget)])
}

func TestManager_RunsOnlyOnMainnetAtHeight(t *testing.T) {
	m := newMock()
	m.codes[common.HexToAddress(testTarget)] = []byte("original")
	m.codes[common.HexToAddress(testSource)] = []byte("patched-code")

	other := upgrades.NewHardForkManager("ENI Network")
	other.RegisterHandler(newTestHandler(m))
	require.False(t, other.TargetHeightReached(ctxAt("ENI Network", testHeight)))

	mgr := upgrades.NewHardForkManager(v2.MainnetChainID)
	mgr.RegisterHandler(newTestHandler(m))
	require.False(t, mgr.TargetHeightReached(ctxAt(v2.MainnetChainID, testHeight-1)))
	require.False(t, mgr.TargetHeightReached(ctxAt(v2.MainnetChainID, testHeight+1)))
	require.True(t, mgr.TargetHeightReached(ctxAt(v2.MainnetChainID, testHeight)))
	mgr.ExecuteForTargetHeight(ctxAt(v2.MainnetChainID, testHeight))
	require.Equal(t, []byte("patched-code"), m.codes[common.HexToAddress(testTarget)])
}

func TestMainnetConstants(t *testing.T) {
	require.Equal(t, "ENI Mainnet", v2.MainnetChainID)
	want := map[string]string{
		"ROAM":   "0xF41CEfef1E03e943732c366CBd65ff43C26A704f",
		"BNB":    "0x55Baa1b7F195912687402DAF96eBF40792071F85",
		"1Piece": "0xF1698adD22f8948C14a31a4343fd3D28E318E0bd",
	}
	require.Len(t, v2.MainnetSwaps, len(want))
	seen := map[common.Address]bool{}
	for _, s := range v2.MainnetSwaps {
		require.Equal(t, want[s.Token], s.Target, s.Token)
		require.False(t, seen[common.HexToAddress(s.Target)], "duplicate target")
		seen[common.HexToAddress(s.Target)] = true
	}
	if v2.Enabled() {
		require.Greater(t, v2.MainnetHeight, int64(31131657), "must be after the v1 fork")
		for _, s := range v2.MainnetSwaps {
			src := common.HexToAddress(s.Source)
			require.False(t, seen[src], "a source must not be a target or reused")
			seen[src] = true
		}
	}
}
