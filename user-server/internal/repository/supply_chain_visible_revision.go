package repository

import "hivemtk-user/internal/model"

func SupplyChainVisibleRevision(current, substantive uint) uint {
	if substantive > 0 && substantive <= current {
		return substantive
	}
	return current
}

func SupplyChainItemVisibleRevision(item model.SupplyChainItem) uint {
	return SupplyChainVisibleRevision(item.CurrentRevision, item.SubstantiveRevision)
}
