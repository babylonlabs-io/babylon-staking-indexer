package db

import (
	"context"
	"fmt"

	"github.com/babylonlabs-io/babylon-staking-indexer/internal/db/model"
	"github.com/babylonlabs-io/babylon-staking-indexer/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (db *Database) SaveNewTimeLockExpire(
	ctx context.Context,
	stakingTxHashHex string,
	expireHeight uint32,
	subState types.DelegationSubState,
) error {
	tlDoc := model.NewTimeLockDocument(stakingTxHashHex, expireHeight, subState)
	_, err := db.collection(model.TimeLockCollection).UpdateOne(ctx, tlDoc, bson.M{"$setOnInsert": tlDoc}, options.Update().SetUpsert(true))
	return err
}

// todo change type from uint64 to something else cause bson.M{"$lte": math.MaxUint64} fails during marshaling
func (db *Database) FindExpiredDelegations(ctx context.Context, btcTipHeight, limit uint64) ([]model.TimeLockDocument, error) {
	client := db.collection(model.TimeLockCollection)
	filter := bson.M{"expire_height": bson.M{"$lte": btcTipHeight}}

	opts := options.Find().SetLimit(int64(limit))
	cursor, err := client.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var delegations []model.TimeLockDocument
	if err = cursor.All(ctx, &delegations); err != nil {
		return nil, err
	}

	return delegations, nil
}

func (db *Database) DeleteExpiredDelegation(ctx context.Context, timer model.TimeLockDocument) error {
	result, err := db.collection(model.TimeLockCollection).DeleteOne(ctx, timer)
	if err != nil {
		return err
	}

	if result.DeletedCount == 0 {
		return fmt.Errorf("no expired delegation found with stakingTxHashHex %v", timer.StakingTxHashHex)
	}

	return nil
}

func (db *Database) FindExpiringDelegations(ctx context.Context, btcHeight uint32, limit uint64) ([]model.BTCDelegationDetails, error) {
	expiry := bson.M{"$subtract": bson.A{"$end_height", "$unbonding_time"}}
	filter := bson.M{
		"state":        types.StateActive,
		"start_height": bson.M{"$gt": 0},
		"$expr": bson.M{"$and": bson.A{
			bson.M{"$gt": bson.A{expiry, "$start_height"}},
			bson.M{"$lte": bson.A{expiry, btcHeight}},
		}},
	}
	cursor, err := db.collection(model.BTCDelegationDetailsCollection).Find(ctx, filter, options.Find().SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var stakes []model.BTCDelegationDetails
	err = cursor.All(ctx, &stakes)
	return stakes, err
}
