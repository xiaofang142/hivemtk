package channelgroup

import "testing"

func TestInitialSeedsReturnDefensiveCopies(t *testing.T) {
	seeds := InitialSeeds()
	if len(seeds) == 0 {
		t.Fatal("expected seeded channel groups")
	}
	seed := seeds[0]
	seed.Code = "mutated"
	seed.Transports[0] = "mutated"
	seed.Capabilities["bridge_outbox"] = false
	seeds[0] = seed

	next := InitialSeeds()
	if next[0].Code != CodeSageX || next[0].Transports[0] != "http" || next[0].Capabilities["bridge_outbox"] != true {
		t.Fatalf("InitialSeeds exposed mutable shared state: %+v", next[0])
	}

	byCode, ok := SeedByCode(CodeSageX)
	if !ok {
		t.Fatal("expected sagex seed")
	}
	byCode.Transports[0] = "mutated"
	byCode.Capabilities["bridge_outbox"] = false
	again, _ := SeedByCode(CodeSageX)
	if again.Transports[0] != "http" || again.Capabilities["bridge_outbox"] != true {
		t.Fatalf("SeedByCode exposed mutable shared state: %+v", again)
	}
}
