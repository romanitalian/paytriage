package retrieve

import (
	"testing"

	"github.com/romanitalian/paytriage/internal/store"
)

func hits(ids ...int64) []store.Hit {
	out := make([]store.Hit, len(ids))
	for i, id := range ids {
		out[i] = store.Hit{ChunkID: id}
	}
	return out
}

func ids(hs []store.Hit) []int64 {
	out := make([]int64, len(hs))
	for i, h := range hs {
		out[i] = h.ChunkID
	}
	return out
}

func TestFuseRewardsAgreement(t *testing.T) {
	// Chunk 3 is second in both lists; 1 and 9 top one list each. Agreement wins.
	got := ids(Fuse(60, 3, hits(1, 3, 4), hits(9, 3, 5)))
	if got[0] != 3 {
		t.Fatalf("got %v, want 3 first", got)
	}
}

func TestFuseOneSidedHitsKeepOrder(t *testing.T) {
	got := ids(Fuse(60, 4, hits(1, 2), hits(7, 8)))
	// 1 and 7 tie at rank 1; tie broken by best rank then id -> 1, 7, then 2, 8.
	want := []int64{1, 7, 2, 8}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestFuseTruncatesAndScores(t *testing.T) {
	// 3: 1/63 + 1/61 ≈ 0.0323 beats 1: 1/61 ≈ 0.0164 and 2: 1/62 ≈ 0.0161; k=2 drops 2.
	got := Fuse(60, 2, hits(1, 2, 3), hits(3))
	if len(got) != 2 || got[0].ChunkID != 3 || got[1].ChunkID != 1 {
		t.Fatalf("got %v, want [3 1]", ids(got))
	}
	if want := 1.0/63 + 1.0/61; got[0].Score != want {
		t.Fatalf("score = %v, want %v", got[0].Score, want)
	}
}

func TestParseMode(t *testing.T) {
	for _, s := range []string{"vector", "fulltext", "hybrid"} {
		if _, err := ParseMode(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ParseMode("bm25"); err == nil {
		t.Fatal("expected error")
	}
}
