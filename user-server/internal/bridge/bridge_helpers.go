package bridge

import "context"

type OwnershipChecker func(ctx context.Context, uid uint, channel, accountID string) (bool, uint, error)

var GlobalOwnershipChecker OwnershipChecker

func RegisterOwnershipChecker(fn OwnershipChecker) {
	GlobalOwnershipChecker = fn
}
