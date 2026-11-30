package keeper_test

import (
	"cosmossdk.io/math"

	i "github.com/bcp-innovations/hyperlane-cosmos/tests/integration"
	"github.com/bcp-innovations/hyperlane-cosmos/util"
	"github.com/bcp-innovations/hyperlane-cosmos/x/core/02_post_dispatch/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("hook_igp_test.go", Ordered, func() {
	var s *i.KeeperTestSuite
	var creator i.TestValidatorAddress

	var mailboxId util.HexAddress
	var hookId util.HexAddress

	const igpDenom = "uatom"
	const actualDenom = "uosmo"

	BeforeEach(func() {
		s = i.NewCleanChain()
		creator = i.GenerateTestValidatorAddress("Creator")

		err := s.MintBaseCoins(creator.Address, 1_000_000)
		Expect(err).To(BeNil())

		mailboxId, err = createDummyMailbox(s, creator.Address)
		Expect(err).To(BeNil())

		hookId, err = createDummyIgp(s, creator.Address, igpDenom)
		Expect(err).To(BeNil())

		_, err = s.RunTx(&types.MsgSetDestinationGasConfig{
			Owner: creator.Address,
			IgpId: hookId,
			DestinationGasConfig: &types.DestinationGasConfig{
				RemoteDomain: 2,
				GasOracle: &types.GasOracle{
					TokenExchangeRate: math.NewInt(1e10),
					GasPrice:          math.NewInt(1e9),
				},
				GasOverhead: math.NewInt(100000),
			},
		})
		Expect(err).To(BeNil())
	})

	It("IGP PayForGas should not fail on free IGP", func() {
		// Set gas config to be gas-free
		_, err := s.RunTx(&types.MsgSetDestinationGasConfig{
			Owner: creator.Address,
			IgpId: hookId,
			DestinationGasConfig: &types.DestinationGasConfig{
				RemoteDomain: 2,
				GasOracle: &types.GasOracle{
					TokenExchangeRate: math.NewInt(1e10),
					GasPrice:          math.ZeroInt(), // NO GAS PAYMENT NEEDED
				},
				GasOverhead: math.NewInt(100000),
			},
		})
		Expect(err).To(BeNil())

		recipient, err := util.DecodeHexAddress("0x00000000000000000000000000000000000000000000000000000000deadbeef")
		Expect(err).To(BeNil())

		sender, err := util.DecodeHexAddress("0x0000000000000000000000007fa9385be102ac3eac297483dd6233d62b3e1496")
		Expect(err).To(BeNil())

		message := util.HyperlaneMessage{
			Version:     1,
			Nonce:       0,
			Origin:      1,
			Sender:      sender,
			Destination: 2,
			Recipient:   recipient,
			Body:        []byte("test"),
		}

		metadata := util.StandardHookMetadata{
			Address:            creator.AccAddress,
			GasLimit:           math.NewInt(100000),
			CustomHookMetadata: nil,
		}

		// Try PostDispatch with different maxFee denom

		// igpDenom != actualDenom
		maxFee := sdk.NewCoins(sdk.NewCoin(igpDenom, math.NewInt(50)))
		_, err = s.App().HyperlaneKeeper.PostDispatch(s.Ctx(), mailboxId, hookId, metadata, message, maxFee)
		Expect(err).To(BeNil())

		// igpDenom == actualDenom
		maxFee = sdk.NewCoins(sdk.NewCoin(actualDenom, math.NewInt(50)))
		_, err = s.App().HyperlaneKeeper.PostDispatch(s.Ctx(), mailboxId, hookId, metadata, message, maxFee)
		Expect(err).To(BeNil())
	})

	It("IGP PayForGas should fail when any required payment exceeds maxFee", func() {
		recipient, err := util.DecodeHexAddress("0x00000000000000000000000000000000000000000000000000000000deadbeef")
		Expect(err).To(BeNil())

		sender, err := util.DecodeHexAddress("0x0000000000000000000000007fa9385be102ac3eac297483dd6233d62b3e1496")
		Expect(err).To(BeNil())

		message := util.HyperlaneMessage{
			Version:     1,
			Nonce:       0,
			Origin:      1,
			Sender:      sender,
			Destination: 2,
			Recipient:   recipient,
			Body:        []byte("test"),
		}

		metadata := util.StandardHookMetadata{
			Address:            creator.AccAddress,
			GasLimit:           math.NewInt(100000),
			CustomHookMetadata: nil,
		}

		// igpDenom != actualDenom
		maxFee := sdk.NewCoins(sdk.NewCoin(actualDenom, math.NewInt(50)))

		_, err = s.App().HyperlaneKeeper.PostDispatch(s.Ctx(), mailboxId, hookId, metadata, message, maxFee)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("required payment exceeds max hyperlane fee"))
	})

	DescribeTable("accepts an empty fee ceiling only for a valid zero quote", func(price, rate math.Int, maxFee sdk.Coins) {
		_, err := s.RunTx(&types.MsgSetDestinationGasConfig{
			Owner: creator.Address,
			IgpId: hookId,
			DestinationGasConfig: &types.DestinationGasConfig{
				RemoteDomain: 2,
				GasOracle:    &types.GasOracle{GasPrice: price, TokenExchangeRate: rate},
				GasOverhead:  math.NewInt(100000),
			},
		})
		Expect(err).To(BeNil())

		ctx := s.Ctx().WithEventManager(sdk.NewEventManager())
		before := s.App().BankKeeper.GetAllBalances(ctx, creator.AccAddress)
		charged, err := s.App().HyperlaneKeeper.PostDispatch(ctx, mailboxId, hookId,
			util.StandardHookMetadata{Address: creator.AccAddress, GasLimit: math.NewInt(100000)},
			util.HyperlaneMessage{Destination: 2}, maxFee)
		Expect(err).To(BeNil())
		Expect(charged).To(BeEmpty())
		Expect(s.App().BankKeeper.GetAllBalances(ctx, creator.AccAddress)).To(Equal(before))
		igp, err := s.App().HyperlaneKeeper.PostDispatchKeeper.Igps.Get(ctx, hookId.GetInternalId())
		Expect(err).To(BeNil())
		Expect(igp.ClaimableFees).To(BeEmpty())
		Expect(ctx.EventManager().Events()).To(BeEmpty())
	},
		Entry("zero price", math.ZeroInt(), math.NewInt(1e10), sdk.NewCoins()),
		Entry("nil ceiling", math.ZeroInt(), math.NewInt(1e10), sdk.Coins(nil)),
		Entry("zero exchange rate", math.NewInt(1e9), math.ZeroInt(), sdk.NewCoins()),
		Entry("payment rounds to zero", math.OneInt(), math.OneInt(), sdk.NewCoins()),
	)

	It("rejects an empty fee ceiling when payment is positive", func() {
		_, err := s.App().HyperlaneKeeper.PostDispatch(s.Ctx(), mailboxId, hookId,
			util.StandardHookMetadata{Address: creator.AccAddress, GasLimit: math.NewInt(100000)},
			util.HyperlaneMessage{Destination: 2}, sdk.NewCoins())
		Expect(err).To(MatchError("maxFee is required"))
	})

	It("validates destination configuration before accepting an empty fee ceiling", func() {
		_, err := s.App().HyperlaneKeeper.PostDispatch(s.Ctx(), mailboxId, hookId,
			util.StandardHookMetadata{Address: creator.AccAddress, GasLimit: math.NewInt(100000)},
			util.HyperlaneMessage{Destination: 3}, sdk.NewCoins())
		Expect(err).To(MatchError("remote domain 3 is not supported"))
	})

})

func createDummyIgp(s *i.KeeperTestSuite, creator string, denom string) (util.HexAddress, error) {
	res, err := s.RunTx(&types.MsgCreateIgp{
		Owner: creator,
		Denom: denom,
	})
	if err != nil {
		return [32]byte{}, err
	}

	var response types.MsgCreateIgpResponse
	err = proto.Unmarshal(res.MsgResponses[0].Value, &response)
	if err != nil {
		return [32]byte{}, err
	}

	return response.Id, nil
}
