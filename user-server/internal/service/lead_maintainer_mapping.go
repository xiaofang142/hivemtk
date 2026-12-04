package service

type LeadMaintainerMap []LeadMaintainerEntry

type LeadMaintainerEntry struct {
	Maintainer string   `json:"maintainer"`
	Accounts   []string `json:"accounts"`
}

func (m LeadMaintainerMap) MaintainersFor(account string) []string {
	var out []string
	for _, e := range m {
		for _, a := range e.Accounts {
			if a == account {
				out = append(out, e.Maintainer)
				break
			}
		}
	}
	return out
}
