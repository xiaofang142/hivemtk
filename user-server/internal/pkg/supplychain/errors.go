package supplychain

import "errors"

var (
	ErrAccountGroupUnavailable    = errors.New("supply-chain account group repository unavailable")
	ErrAccountGroupNotFound       = errors.New("supply-chain account group or channel account not found")
	ErrAccountGroupConflict       = errors.New("supply-chain account group version conflict")
	ErrAccountGroupAdminForbidden = errors.New("supply-chain account group tenant administrator forbidden")
)
