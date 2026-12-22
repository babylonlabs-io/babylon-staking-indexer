package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/babylonlabs-io/babylon-staking-indexer/internal/db"
	"github.com/babylonlabs-io/babylon-staking-indexer/internal/observability/metrics"
	"github.com/babylonlabs-io/babylon-staking-indexer/internal/types"
	"github.com/babylonlabs-io/babylon-staking-indexer/internal/utils/poller"
)

func (s *Service) StartExpiryChecker(ctx context.Context) {
	expiryCheckerPoller := poller.NewPoller(
		s.cfg.Poller.ExpiryCheckerPollingInterval,
		metrics.RecordPollerDuration("check_expiry", s.checkExpiry),
	)
	go expiryCheckerPoller.Start(ctx)
}

func (s *Service) checkExpiry(ctx context.Context) error {
	btcTip, err := s.btc.GetTipHeight(ctx)
	if err != nil {
		return fmt.Errorf("failed to get BTC tip height: %w", err)
	}
	metrics.RecordBtcTipHeight(btcTip)

	// Run the timelocks also when the sunset check fails.
	sunsetErr := s.reconcileSunset(ctx)
	timelocksErr := s.processTimelocks(ctx, btcTip)

	return errors.Join(sunsetErr, timelocksErr)
}

func (s *Service) reconcileSunset(ctx context.Context) error {
	height, err := s.db.GetLastProcessedBbnHeight(ctx)
	if err != nil || height <= 1 {
		return err
	}
	// Allow the next BeginBlock to process any expiry events for this BTC tip.
	tip, sunset, err := s.bbn.BTCTipIfSunset(ctx, height-1)
	if err != nil || !sunset {
		return err
	}

	if err := s.db.DeactivateFinalityProviders(ctx); err != nil {
		return err
	}
	return s.expireActiveDelegations(ctx, tip)
}

func (s *Service) expireActiveDelegations(ctx context.Context, tip uint32) error {
	stakes, err := s.db.FindExpiringDelegations(ctx, tip, s.cfg.Poller.ExpiredDelegationsLimit)
	if err != nil {
		return err
	}
	for i := range stakes {
		stake := &stakes[i]
		if err := s.expireDelegation(ctx, stake, db.WithBtcHeight(stake.EndHeight-stake.UnbondingTime)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) processTimelocks(ctx context.Context, btcTip uint64) error {
	timers, err := s.db.FindExpiredDelegations(ctx, btcTip, s.cfg.Poller.ExpiredDelegationsLimit)
	if err != nil {
		return fmt.Errorf("failed to find expired delegations: %w", err)
	}
	metrics.RecordExpiredDelegationsCount(len(timers))
	for _, timer := range timers {
		states, err := types.QualifiedStatesForWithdrawable(timer.DelegationSubState)
		if err != nil {
			return err
		}
		err = s.db.UpdateBTCDelegationState(ctx, timer.StakingTxHashHex, states, types.StateWithdrawable,
			db.WithSubState(timer.DelegationSubState), db.WithBtcHeight(timer.ExpireHeight),
			// A stale timer of a different path must not complete this delegation.
			db.WithCurrentSubState(timer.DelegationSubState))
		if err != nil && !db.IsNotFoundError(err) {
			return fmt.Errorf("failed to mark %s withdrawable: %w", timer.StakingTxHashHex, err)
		}

		if err := s.db.DeleteExpiredDelegation(ctx, timer); err != nil {
			return fmt.Errorf("failed to delete expired delegation: %w", err)
		}
	}
	return nil
}
