package goeni

import (
	"context"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/core/store"
	"cosmossdk.io/depinject"
	"cosmossdk.io/log"
	cosmossdk_io_math "cosmossdk.io/math"
	"encoding/json"
	"fmt"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	cdctypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	"github.com/eni-chain/go-eni/app/upgrades"
	upgradev1 "github.com/eni-chain/go-eni/app/upgrades/v1"
	upgradev2 "github.com/eni-chain/go-eni/app/upgrades/v2"
	"github.com/eni-chain/go-eni/precompiles/ed25519Verify"
	ContractNodeLog "github.com/eni-chain/go-eni/precompiles/nodeLog"
	"github.com/eni-chain/go-eni/syscontract"
	syscontractSdk "github.com/eni-chain/go-eni/syscontract/genesis/sdk"
	epochtypes "github.com/eni-chain/go-eni/x/epoch/keeper"
	"github.com/ethereum/go-ethereum/common"

	//evmKeeper "github.com/eni-chain/go-eni/x/evm/keeper"
	evmKeeper "github.com/cosmos/cosmos-sdk/x/evm/keeper"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"

	// this line is used by starport scaffolding # 1

	modulev1 "github.com/eni-chain/go-eni/api/goeni/goeni/module"
	"github.com/eni-chain/go-eni/x/goeni/keeper"
	"github.com/eni-chain/go-eni/x/goeni/types"
)

var (
	_ module.AppModuleBasic      = (*AppModule)(nil)
	_ module.AppModuleSimulation = (*AppModule)(nil)
	_ module.HasGenesis          = (*AppModule)(nil)
	_ module.HasInvariants       = (*AppModule)(nil)
	_ module.HasConsensusVersion = (*AppModule)(nil)

	_ appmodule.AppModule       = (*AppModule)(nil)
	_ appmodule.HasBeginBlocker = (*AppModule)(nil)
	_ appmodule.HasEndBlocker   = (*AppModule)(nil)
)

var _ = ed25519Verify.AddEd25519VerifyToVM()
var _ = ContractNodeLog.AddNodeLogToVM()

//var EpochNum uint64 = 1

// ----------------------------------------------------------------------------
// AppModuleBasic
// ----------------------------------------------------------------------------

// AppModuleBasic implements the AppModuleBasic interface that defines the
// independent methods a Cosmos SDK module needs to implement.
type AppModuleBasic struct {
	cdc codec.BinaryCodec
}

func NewAppModuleBasic(cdc codec.BinaryCodec) AppModuleBasic {
	return AppModuleBasic{cdc: cdc}
}

// Name returns the name of the module as a string.
func (AppModuleBasic) Name() string {
	return types.ModuleName
}

// RegisterLegacyAminoCodec registers the amino codec for the module, which is used
// to marshal and unmarshal structs to/from []byte in order to persist them in the module's KVStore.
func (AppModuleBasic) RegisterLegacyAminoCodec(cdc *codec.LegacyAmino) {}

// RegisterInterfaces registers a module's interface types and their concrete implementations as proto.Message.
func (a AppModuleBasic) RegisterInterfaces(reg cdctypes.InterfaceRegistry) {
	types.RegisterInterfaces(reg)
}

// DefaultGenesis returns a default GenesisState for the module, marshalled to json.RawMessage.
// The default GenesisState need to be defined by the module developer and is primarily used for testing.
func (AppModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(types.DefaultGenesis())
}

// ValidateGenesis used to validate the GenesisState, given in its json.RawMessage form.
func (AppModuleBasic) ValidateGenesis(cdc codec.JSONCodec, config client.TxEncodingConfig, bz json.RawMessage) error {
	var genState types.GenesisState
	if err := cdc.UnmarshalJSON(bz, &genState); err != nil {
		return fmt.Errorf("failed to unmarshal %s genesis state: %w", types.ModuleName, err)
	}
	return genState.Validate()
}

// RegisterGRPCGatewayRoutes registers the gRPC Gateway routes for the module.
func (AppModuleBasic) RegisterGRPCGatewayRoutes(clientCtx client.Context, mux *runtime.ServeMux) {
	if err := types.RegisterQueryHandlerClient(context.Background(), mux, types.NewQueryClient(clientCtx)); err != nil {
		panic(err)
	}
}

// ----------------------------------------------------------------------------
// AppModule
// ----------------------------------------------------------------------------

// AppModule implements the AppModule interface that defines the inter-dependent methods that modules need to implement
type AppModule struct {
	AppModuleBasic

	keeper          keeper.Keeper
	accountKeeper   types.AccountKeeper
	bankKeeper      types.BankKeeper
	EvmKeeper       *evmKeeper.Keeper
	EpochKeeper     epochtypes.Keeper
	HardForkManager *upgrades.HardForkManager
	forkInitialized bool
}

func NewAppModule(
	cdc codec.Codec,
	keeper keeper.Keeper,
	accountKeeper types.AccountKeeper,
	bankKeeper types.BankKeeper,
	EvmKeeper *evmKeeper.Keeper,
	EpochKeeper epochtypes.Keeper,
) *AppModule {
	return &AppModule{
		AppModuleBasic: NewAppModuleBasic(cdc),
		keeper:         keeper,
		accountKeeper:  accountKeeper,
		bankKeeper:     bankKeeper,
		EvmKeeper:      EvmKeeper,
		EpochKeeper:    EpochKeeper,
	}
}

// RegisterServices registers a gRPC query service to respond to the module-specific gRPC queries
func (am AppModule) RegisterServices(cfg module.Configurator) {
	types.RegisterMsgServer(cfg.MsgServer(), keeper.NewMsgServerImpl(am.keeper))
	types.RegisterQueryServer(cfg.QueryServer(), am.keeper)
}

// RegisterInvariants registers the invariants of the module. If an invariant deviates from its predicted value, the InvariantRegistry triggers appropriate logic (most often the chain will be halted)
func (am AppModule) RegisterInvariants(_ sdk.InvariantRegistry) {}

// InitGenesis performs the module's genesis initialization. It returns no validator updates.
func (am AppModule) InitGenesis(ctx sdk.Context, cdc codec.JSONCodec, gs json.RawMessage) {
	var genState types.GenesisState
	// Initialize global index to index in genesis state
	cdc.MustUnmarshalJSON(gs, &genState)

	InitGenesis(ctx, am.keeper, genState)
}

// ExportGenesis returns the module's exported genesis state as raw JSON bytes.
func (am AppModule) ExportGenesis(ctx sdk.Context, cdc codec.JSONCodec) json.RawMessage {
	genState := ExportGenesis(ctx, am.keeper)
	return cdc.MustMarshalJSON(genState)
}

// ConsensusVersion is a sequence number for state-breaking change of the module.
// It should be incremented on each consensus-breaking change introduced by the module.
// To avoid wrong/empty versions, the initial version should be set to 1.
func (AppModule) ConsensusVersion() uint64 { return 1 }

// BeginBlock contains the logic that is automatically triggered at the beginning of each block.
// The begin block implementation is optional.
func (am *AppModule) BeginBlock(goCtx context.Context) error {
	ctx := sdk.UnwrapSDKContext(goCtx)
	if ctx.BlockHeight() == 1 {
		// Temporary annotation fixes for consistency
		ctx = ctx.WithMultiStore(ctx.MultiStore().CacheMultiStore())
		syscontract.SetupSystemContracts(ctx, am.EvmKeeper)
	}

	// Initialize HardForkManager on first call (chain ID is only available at runtime)
	if !am.forkInitialized {
		chainID := ctx.ChainID()
		ctx.Logger().Info(fmt.Sprintf("[HardFork] Initializing HardForkManager for chainID=%s at height=%d", chainID, ctx.BlockHeight()))
		am.HardForkManager = upgrades.NewHardForkManager(chainID)
		am.HardForkManager.RegisterHandler(upgradev1.NewTestnetHandler(am.EvmKeeper))
		am.HardForkManager.RegisterHandler(upgradev1.NewMainnetHandler(am.EvmKeeper))
		if upgradev2.Enabled() {
			am.HardForkManager.RegisterHandler(upgradev2.NewMainnetHandler(am.EvmKeeper))
		}
		am.forkInitialized = true
		ctx.Logger().Info("[HardFork] HardForkManager initialized and handlers registered")
	}

	// Execute hard fork handlers if the target height is reached
	if am.HardForkManager.TargetHeightReached(ctx) {
		ctx.Logger().Info(fmt.Sprintf("[HardFork] Target height reached! height=%d, executing hard fork handlers...", ctx.BlockHeight()))
		am.HardForkManager.ExecuteForTargetHeight(ctx)
		ctx.Logger().Info(fmt.Sprintf("[HardFork] All hard fork handlers executed successfully at height=%d", ctx.BlockHeight()))
	}

	return nil
}

// EndBlock contains the logic that is automatically triggered at the end of each block.
// The end block implementation is optional.
//
//	func (am AppModule) EndBlock(_ context.Context) error {
//		return nil
//	}

func (am AppModule) EndBlock(goCtx context.Context) error {
	ctx := sdk.UnwrapSDKContext(goCtx)
	hub, err := syscontractSdk.NewHub(am.EvmKeeper)
	if err != nil {
		return err
	}

	header := ctx.BlockHeader()
	proposerBytes := header.GetProposerAddress()
	node := common.Address(proposerBytes)

	moduleAddr := am.EvmKeeper.AccountKeeper().GetModuleAddress(authtypes.FeeCollectorName)
	caller := common.Address(moduleAddr)
	operator, reward, err := hub.BlockReward(ctx, caller, node)
	if err != nil {
		return err
	}
	if reward.Uint64() == 0 {
		return nil
	}

	//logger := ctx.Logger().With("module", types.ModuleName)
	ctx.Logger().Info(fmt.Sprintf("Block reward for %x is %v", operator, reward.Uint64()))

	eniOpe := am.EvmKeeper.GetEniAddressOrDefault(ctx, operator)
	denom := am.EvmKeeper.GetBaseDenom(ctx)
	coin := sdk.Coin{Denom: denom, Amount: cosmossdk_io_math.NewIntFromBigInt(reward)}
	am.EvmKeeper.BankKeeper().AddCoins(ctx, eniOpe, sdk.NewCoins(coin))
	return nil
}

// IsOnePerModuleType implements the depinject.OnePerModuleType interface.
func (am AppModule) IsOnePerModuleType() {}

// IsAppModule implements the appmodule.AppModule interface.
func (am AppModule) IsAppModule() {}

// ----------------------------------------------------------------------------
// App Wiring Setup
// ----------------------------------------------------------------------------

func init() {
	appmodule.Register(
		&modulev1.Module{},
		appmodule.Provide(ProvideModule),
	)
}

type ModuleInputs struct {
	depinject.In

	StoreService store.KVStoreService
	Cdc          codec.Codec
	Config       *modulev1.Module
	Logger       log.Logger

	AccountKeeper types.AccountKeeper
	BankKeeper    types.BankKeeper
	EvmKeeper     *evmKeeper.Keeper
	EpochKeeper   epochtypes.Keeper
	//authAccountKeeper *authkeeper.AccountKeeper
}

type ModuleOutputs struct {
	depinject.Out

	GoeniKeeper keeper.Keeper
	Module      appmodule.AppModule
}

func ProvideModule(in ModuleInputs) ModuleOutputs {
	// default to governance authority if not provided
	authority := authtypes.NewModuleAddress(govtypes.ModuleName)
	if in.Config.Authority != "" {
		authority = authtypes.NewModuleAddressOrBech32Address(in.Config.Authority)
	}
	k := keeper.NewKeeper(
		in.Cdc,
		in.StoreService,
		in.Logger,
		authority.String(),
		//in.authAccountKeeper,
	)
	m := NewAppModule(
		in.Cdc,
		k,
		in.AccountKeeper,
		in.BankKeeper,
		in.EvmKeeper,
		in.EpochKeeper,
	)

	return ModuleOutputs{GoeniKeeper: k, Module: m}
}
