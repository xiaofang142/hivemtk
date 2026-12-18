package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

var ErrInvalidSupplyChainPairIdentity = errors.New("invalid supply chain pair identity")

type SupplyChainPairItemIdentity struct {
	TenantID uint
	ItemID   string
	Role     string
	Revision int64
}

type SupplyChainPairIdentity struct {
	ID             string
	TenantID       uint
	BuyerItemID    string
	BuyerRevision  int64
	SellerItemID   string
	SellerRevision int64
}

func NormalizeSupplyChainPairIdentity(first, second SupplyChainPairItemIdentity) (SupplyChainPairIdentity, error) {
	first.ItemID = strings.TrimSpace(first.ItemID)
	second.ItemID = strings.TrimSpace(second.ItemID)
	if first.TenantID == 0 || second.TenantID == 0 || first.TenantID != second.TenantID ||
		first.ItemID == "" || second.ItemID == "" || first.Revision <= 0 || second.Revision <= 0 || first.ItemID == second.ItemID {
		return SupplyChainPairIdentity{}, ErrInvalidSupplyChainPairIdentity
	}
	if !((first.Role == "buyer" && second.Role == "seller") ||
		(first.Role == "seller" && second.Role == "buyer")) {
		return SupplyChainPairIdentity{}, ErrInvalidSupplyChainPairIdentity
	}

	identity := SupplyChainPairIdentity{TenantID: first.TenantID}
	if first.Role == "buyer" {
		identity.BuyerItemID = first.ItemID
		identity.BuyerRevision = first.Revision
		identity.SellerItemID = second.ItemID
		identity.SellerRevision = second.Revision
	} else {
		identity.BuyerItemID = second.ItemID
		identity.BuyerRevision = second.Revision
		identity.SellerItemID = first.ItemID
		identity.SellerRevision = first.Revision
	}
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  int64
		SellerItemID   string
		SellerRevision int64
	}{
		TenantID:       identity.TenantID,
		BuyerItemID:    identity.BuyerItemID,
		BuyerRevision:  identity.BuyerRevision,
		SellerItemID:   identity.SellerItemID,
		SellerRevision: identity.SellerRevision,
	})
	if err != nil {
		return SupplyChainPairIdentity{}, err
	}
	hash := sha256.Sum256(canonical)
	identity.ID = hex.EncodeToString(hash[:])
	return identity, nil
}
