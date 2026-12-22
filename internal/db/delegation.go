package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/babylonlabs-io/babylon-staking-indexer/internal/db/model"
	"github.com/babylonlabs-io/babylon-staking-indexer/internal/types"

	"github.com/rs/zerolog/log"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// UpdateOption is a function that modifies update options
type UpdateOption func(*updateOptions)

// updateOptions holds all possible optional parameters
type updateOptions struct {
	subState                *types.DelegationSubState
	bbnHeight               *int64
	btcHeight               *uint32
	stakingSlashingTxInfo   *slashingTxInfo
	unbondingSlashingTxInfo *slashingTxInfo
	withdrawalTxInfo        *withdrawalTxInfo
	stakingStartHeight      *uint32
	stakingEndHeight        *uint32
	stakingBTCTimestamp     *int64
	unbondingBTCTimestamp   *int64
	unbondingStartHeight    *uint32
	bbnEventType            *types.EventType
	currentSubState         *types.DelegationSubState
	alsoFrom                bson.M
}

type slashingTxInfo struct {
	txHex          string
	spendingHeight uint32
	btcTimestamp   int64
}

type withdrawalTxInfo struct {
	txHash string
}

// WithSubState sets the sub-state option
func WithSubState(subState types.DelegationSubState) UpdateOption {
	return func(opts *updateOptions) {
		opts.subState = &subState
	}
}

// WithCurrentSubState permits the update only if the delegation has this sub-state.
func WithCurrentSubState(subState types.DelegationSubState) UpdateOption {
	return func(opts *updateOptions) {
		opts.currentSubState = &subState
	}
}

// WithAlsoFrom permits the update also from this state and sub-state.
func WithAlsoFrom(state types.DelegationState, subState types.DelegationSubState) UpdateOption {
	return func(opts *updateOptions) {
		opts.alsoFrom = bson.M{"state": state, "sub_state": subState}
	}
}

// WithBbnHeight sets the BBN height option
func WithBbnHeight(height int64) UpdateOption {
	return func(opts *updateOptions) {
		opts.bbnHeight = &height
	}
}

// WithBtcHeight sets the BTC height option
func WithBtcHeight(height uint32) UpdateOption {
	return func(opts *updateOptions) {
		opts.btcHeight = &height
	}
}

// WithStakingStartHeight sets the staking start height option
func WithStakingStartHeight(height uint32) UpdateOption {
	return func(opts *updateOptions) {
		opts.stakingStartHeight = &height
	}
}

// WithStakingEndHeight sets the staking end height option
func WithStakingEndHeight(height uint32) UpdateOption {
	return func(opts *updateOptions) {
		opts.stakingEndHeight = &height
	}
}

// WithUnbondingStartHeight sets the unbonding start height option
func WithUnbondingStartHeight(height uint32) UpdateOption {
	return func(opts *updateOptions) {
		opts.unbondingStartHeight = &height
	}
}

// WithStakingBTCTimestamp sets the staking BTC timestamp
func WithStakingBTCTimestamp(btcTimestamp int64) UpdateOption {
	return func(opts *updateOptions) {
		opts.stakingBTCTimestamp = &btcTimestamp
	}
}

// WithUnbondingBTCTimestamp sets the unbonding BTC timestamp
func WithUnbondingBTCTimestamp(btcTimestamp int64) UpdateOption {
	return func(opts *updateOptions) {
		opts.unbondingBTCTimestamp = &btcTimestamp
	}
}

// WithStakingSlashingTx sets the staking slashing transaction details
func WithStakingSlashingTx(txHex string, spendingHeight uint32, btcTimestamp int64) UpdateOption {
	return func(opts *updateOptions) {
		opts.stakingSlashingTxInfo = &slashingTxInfo{
			txHex:          txHex,
			spendingHeight: spendingHeight,
			btcTimestamp:   btcTimestamp,
		}
	}
}

// WithUnbondingSlashingTx sets the unbonding slashing transaction details
func WithUnbondingSlashingTx(txHex string, spendingHeight uint32, btcTimestamp int64) UpdateOption {
	return func(opts *updateOptions) {
		opts.unbondingSlashingTxInfo = &slashingTxInfo{
			txHex:          txHex,
			spendingHeight: spendingHeight,
			btcTimestamp:   btcTimestamp,
		}
	}
}

func WithWithdrawalTx(txHash string) UpdateOption {
	return func(opts *updateOptions) {
		opts.withdrawalTxInfo = &withdrawalTxInfo{
			txHash: txHash,
		}
	}
}

// WithBbnEventType sets the BBN event type option
func WithBbnEventType(eventType types.EventType) UpdateOption {
	return func(opts *updateOptions) {
		opts.bbnEventType = &eventType
	}
}

func (db *Database) SaveNewBTCDelegation(
	ctx context.Context, delegationDoc *model.BTCDelegationDetails,
) error {
	_, err := db.collection(model.BTCDelegationDetailsCollection).
		InsertOne(ctx, delegationDoc)
	if err != nil {
		var writeErr mongo.WriteException
		if errors.As(err, &writeErr) {
			for _, e := range writeErr.WriteErrors {
				if mongo.IsDuplicateKeyError(e) {
					return &DuplicateKeyError{
						Key:     delegationDoc.StakingTxHashHex,
						Message: "delegation already exists",
					}
				}
			}
		}
		return err
	}
	return nil
}

func (db *Database) UpdateBTCDelegationState(
	ctx context.Context,
	stakingTxHash string,
	qualifiedPreviousStates []types.DelegationState,
	newState types.DelegationState,
	opts ...UpdateOption, // Can pass multiple optional parameters
) error {
	if len(qualifiedPreviousStates) == 0 {
		return fmt.Errorf("qualified previous states array cannot be empty")
	}

	options := &updateOptions{}
	for _, opt := range opts {
		opt(options)
	}

	stateRecord := model.StateRecord{
		State: newState,
	}

	previous := bson.M{"state": bson.M{"$in": qualifiedPreviousStates}}
	if options.currentSubState != nil {
		previous["sub_state"] = *options.currentSubState
	}

	allowed := bson.A{previous}
	if options.alsoFrom != nil {
		allowed = append(allowed, options.alsoFrom)
	}

	filter := bson.M{"_id": stakingTxHash, "$or": allowed}

	updateFields := bson.M{
		"state": newState.String(),
	}

	if options.bbnHeight != nil {
		stateRecord.BbnHeight = *options.bbnHeight
	}

	if options.btcHeight != nil {
		stateRecord.BtcHeight = *options.btcHeight
	}

	if options.subState != nil {
		stateRecord.SubState = *options.subState
		updateFields["sub_state"] = options.subState.String()
	}

	if options.stakingSlashingTxInfo != nil {
		updateFields["slashing_tx.slashing_tx_hex"] = options.stakingSlashingTxInfo.txHex
		updateFields["slashing_tx.spending_height"] = options.stakingSlashingTxInfo.spendingHeight
		updateFields["slashing_tx.slashing_btc_timestamp"] = options.stakingSlashingTxInfo.btcTimestamp
	}

	if options.unbondingSlashingTxInfo != nil {
		updateFields["slashing_tx.unbonding_slashing_tx_hex"] = options.unbondingSlashingTxInfo.txHex
		updateFields["slashing_tx.spending_height"] = options.unbondingSlashingTxInfo.spendingHeight
		updateFields["slashing_tx.unbonding_slashing_btc_timestamp"] = options.unbondingSlashingTxInfo.btcTimestamp
	}

	if options.withdrawalTxInfo != nil {
		updateFields["withdrawal_tx.tx_hash"] = options.withdrawalTxInfo.txHash
	}

	if options.stakingStartHeight != nil {
		updateFields["start_height"] = options.stakingStartHeight
	}

	if options.stakingEndHeight != nil {
		updateFields["end_height"] = options.stakingEndHeight
	}

	if options.stakingBTCTimestamp != nil {
		updateFields["staking_btc_timestamp"] = options.stakingBTCTimestamp
	}

	if options.unbondingBTCTimestamp != nil {
		updateFields["unbonding_btc_timestamp"] = options.unbondingBTCTimestamp
	}

	if options.unbondingStartHeight != nil {
		updateFields["unbonding_start_height"] = options.unbondingStartHeight
	}

	if options.bbnEventType != nil {
		stateRecord.BbnEventType = options.bbnEventType.ShortName()
	}

	update := bson.M{
		"$set": updateFields,
		"$push": bson.M{
			"state_history": stateRecord,
		},
	}

	res := db.collection(model.BTCDelegationDetailsCollection).
		FindOneAndUpdate(ctx, filter, update)

	if err := res.Err(); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return &NotFoundError{
				Key:     stakingTxHash,
				Message: "BTC delegation not found or current state is not qualified states",
			}
		}
		return err
	}

	return nil
}

func (db *Database) GetBTCDelegationState(
	ctx context.Context, stakingTxHash string,
) (*types.DelegationState, error) {
	delegation, err := db.GetBTCDelegationByStakingTxHash(ctx, stakingTxHash)
	if err != nil {
		return nil, err
	}
	return &delegation.State, nil
}

func (db *Database) SaveBTCDelegationCovenantSignature(ctx context.Context, stakingTxHash string, covenantBtcPkHex string, signatureHex string, stakeExpansionSignatureHex string) error {
	filter := bson.M{"_id": stakingTxHash}
	values := bson.M{
		"covenant_btc_pk_hex": covenantBtcPkHex,
		"signature_hex":       signatureHex,
	}
	if stakeExpansionSignatureHex != "" {
		values["stake_expansion_signature_hex"] = stakeExpansionSignatureHex
	}

	update := bson.M{
		"$push": bson.M{
			// we keep using old naming for this field (see comment for corresponding field in BTCDelegationDetails struct)
			"covenant_unbonding_signatures": values,
		},
	}
	_, err := db.collection(model.BTCDelegationDetailsCollection).
		UpdateOne(ctx, filter, update)

	return err
}

func (db *Database) GetBTCDelegationByStakingTxHash(
	ctx context.Context, stakingTxHash string,
) (*model.BTCDelegationDetails, error) {
	filter := bson.M{"_id": stakingTxHash}

	res := db.collection(model.BTCDelegationDetailsCollection).
		FindOne(ctx, filter)

	var delegationDoc model.BTCDelegationDetails
	err := res.Decode(&delegationDoc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, &NotFoundError{
				Key:     stakingTxHash,
				Message: "BTC delegation not found when getting by staking tx hash",
			}
		}
		return nil, err
	}

	return &delegationDoc, nil
}

func (db *Database) GetDelegationsByFinalityProvider(
	ctx context.Context,
	fpBTCPKHex string,
) ([]*model.BTCDelegationDetails, error) {
	filter := bson.M{
		"finality_provider_btc_pks_hex": fpBTCPKHex,
	}

	cursor, err := db.collection(model.BTCDelegationDetailsCollection).
		Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to find delegations: %w", err)
	}
	defer cursor.Close(ctx)

	var delegations []*model.BTCDelegationDetails
	if err := cursor.All(ctx, &delegations); err != nil {
		return nil, fmt.Errorf("failed to decode delegations: %w", err)
	}

	log.Ctx(ctx).Printf("Found %d delegations for finality provider %s",
		len(delegations),
		fpBTCPKHex,
	)
	return delegations, nil
}

func (db *Database) SaveBTCDelegationSlashingTxHex(
	ctx context.Context,
	stakingTxHash string,
	slashingTxHex string,
	spendingHeight uint32,
) error {
	filter := bson.M{"_id": stakingTxHash}
	update := bson.M{
		"$set": bson.M{
			"slashing_tx.slashing_tx_hex": slashingTxHex,
			"slashing_tx.spending_height": spendingHeight,
		},
	}
	result, err := db.collection(model.BTCDelegationDetailsCollection).
		UpdateOne(ctx, filter, update)
	if err != nil {
		return err
	}

	if result.MatchedCount == 0 {
		return &NotFoundError{
			Key:     stakingTxHash,
			Message: "BTC delegation not found when updating slashing tx hex",
		}
	}

	return nil
}

func (db *Database) SaveBTCDelegationUnbondingSlashingTxHex(
	ctx context.Context,
	stakingTxHash string,
	unbondingSlashingTxHex string,
	spendingHeight uint32,
) error {
	filter := bson.M{"_id": stakingTxHash}
	update := bson.M{
		"$set": bson.M{
			"slashing_tx.unbonding_slashing_tx_hex": unbondingSlashingTxHex,
			"slashing_tx.spending_height":           spendingHeight,
		},
	}
	result, err := db.collection(model.BTCDelegationDetailsCollection).
		UpdateOne(ctx, filter, update)
	if err != nil {
		return err
	}

	if result.MatchedCount == 0 {
		return &NotFoundError{
			Key:     stakingTxHash,
			Message: "BTC delegation not found when updating unbonding slashing tx hex",
		}
	}

	return nil
}

func (db *Database) GetBTCDelegationsByStates(
	ctx context.Context,
	states []types.DelegationState,
) ([]*model.BTCDelegationDetails, error) {
	// Convert states to a slice of strings
	stateStrings := make([]string, len(states))
	for i, state := range states {
		stateStrings[i] = state.String()
	}

	filter := bson.M{"state": bson.M{"$in": stateStrings}}

	cursor, err := db.collection(model.BTCDelegationDetailsCollection).
		Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var delegations []*model.BTCDelegationDetails
	if err := cursor.All(ctx, &delegations); err != nil {
		return nil, err
	}

	return delegations, nil
}

func (db *Database) GetDelegationsWithEmptyStakerAddress(ctx context.Context) ([]model.BTCDelegationDetails, error) {
	// either staker_babylon_address doesn't exist or contains empty string
	filter := bson.M{
		"$or": []bson.M{
			{"staker_babylon_address": bson.M{"$exists": false}},
			{"staker_babylon_address": ""},
		},
	}

	cursor, err := db.collection(model.BTCDelegationDetailsCollection).
		Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to find delegations: %w", err)
	}
	defer cursor.Close(ctx)

	var delegations []model.BTCDelegationDetails
	if err := cursor.All(ctx, &delegations); err != nil {
		return nil, fmt.Errorf("failed to decode delegations: %w", err)
	}

	return delegations, nil
}

func (db *Database) UpdateDelegationStakerBabylonAddress(ctx context.Context, stakingTxHash, stakerAddr string) error {
	filter := bson.M{"_id": stakingTxHash}
	update := bson.M{
		"$set": bson.M{
			"staker_babylon_address": stakerAddr,
		},
	}
	_, err := db.collection(model.BTCDelegationDetailsCollection).
		UpdateOne(ctx, filter, update)

	return err
}
