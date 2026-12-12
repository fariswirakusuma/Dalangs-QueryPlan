package cost

import (
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

func TestOrderSatisfiesIsAPrefixMatch(t *testing.T) {
	have := []string{"ID", "created_at"}
	cases := []struct {
		want []string
		ok   bool
	}{
		{nil, true},
		{[]string{"id"}, true},
		{[]string{"id", "CREATED_AT"}, true},
		{[]string{"created_at"}, false},
		{[]string{"id", "created_at", "extra"}, false},
	}
	for _, tc := range cases {
		if got := OrderSatisfies(have, tc.want); got != tc.ok {
			t.Fatalf("OrderSatisfies(%v, %v) = %v, want %v", have, tc.want, got, tc.ok)
		}
	}
}

func TestIndexScanCarriesLeadingOrder(t *testing.T) {
	tbl := catalog.Table{Name: "orders", Rows: 1_000_000, PageSize: 8192,
		Columns: []catalog.Column{{Name: "id", Distinct: 1_000_000}}}
	idx := catalog.Index{Name: "idx_orders_id", Columns: []string{"id", "created_at"}}
	tbl = tbl.EnsureIndex(idx)

	scan := IndexScan(tbl, idx, 0.001)
	if !OrderSatisfies(scan.Order, []string{"id"}) || !OrderSatisfies(scan.Order, []string{"id", "created_at"}) {
		t.Fatalf("index scan lost its order: %v", scan.Order)
	}
	covering := catalog.Index{Name: "idx_cover", Columns: []string{"id"}, Include: []string{"created_at"}}
	if got := IndexScanProfile(tbl, covering, 0.001, ProfileFor(DialectPostgres)); got.Op != "IndexOnlyScan" || !OrderSatisfies(got.Order, []string{"id"}) {
		t.Fatalf("index-only scan lost its order: %+v", got)
	}
}

func TestChooseJoinPicksIndexNestedLoopForSelectiveOuter(t *testing.T) {
	inner := catalog.Table{Name: "customers", Rows: 200_000, PageSize: 8192,
		Columns: []catalog.Column{{Name: "customer_id", Distinct: 1_000}}}
	inner = inner.EnsureIndex(catalog.Index{Name: "idx_customers_key", Columns: []string{"customer_id"}})

	outer := Node{Op: "IndexScan", Relation: "orders", Rows: 1, Cost: 17}
	innerScan := IndexScan(inner, inner.Indexes[0], 0.001)
	choice := JoinChoice{
		Left: outer, Right: innerScan, JoinSelectivity: 0.001,
		Key: "customer_id", InnerIndexes: inner.Indexes, InnerPages: inner.Pages(),
	}
	op, total, _ := ChooseJoin(choice)
	if op != "IndexNestedLoopJoin" {
		t.Fatalf("selective outer over an indexed key should index-loop, got %s (cost %.2f)", op, total)
	}

	covering := choice
	covering.InnerIndexes = []catalog.Index{{Name: "idx_cover", Columns: []string{"customer_id"}, Covering: true}}
	_, coverTotal, _ := ChooseJoin(covering)
	if coverTotal >= total {
		t.Fatalf("covering index must lower the probe: %.2f vs %.2f", coverTotal, total)
	}
}

func TestChooseJoinPicksHashForLargeUnindexedJoin(t *testing.T) {
	left := Node{Op: "SeqScan", Relation: "orders", Rows: 1_000_000, Cost: 5000}
	right := Node{Op: "SeqScan", Relation: "customers", Rows: 500_000, Cost: 3000}
	op, _, _ := ChooseJoin(JoinChoice{
		Left: left, Right: right, JoinSelectivity: 0.1, Key: "customer_id",
	})
	if op != "HashJoin" {
		t.Fatalf("large unindexed equi-join should hash, got %s", op)
	}
}

func TestChooseJoinPicksMergeWhenBothInputsAreOrdered(t *testing.T) {
	left := Node{Op: "IndexScan", Relation: "a", Rows: 1000, Cost: 4024, Order: []string{"id"}}
	right := Node{Op: "IndexScan", Relation: "b", Rows: 1000, Cost: 4024, Order: []string{"id"}}
	op, total, _ := ChooseJoin(JoinChoice{
		Left: left, Right: right, JoinSelectivity: 0.001, Key: "id",
	})
	if op != "MergeJoin" {
		t.Fatalf("two key-ordered inputs should merge, got %s", op)
	}
	if want := left.Cost + right.Cost + (left.Rows+right.Rows)*CPUPerRow; total != want {
		t.Fatalf("merge cost %.2f, want %.2f (no sort charged)", total, want)
	}

	// One unordered side still allows a merge, but the sort must be charged.
	right.Order = nil
	_, sorted, _ := ChooseJoin(JoinChoice{
		Left: left, Right: right, JoinSelectivity: 0.001, Key: "id",
	})
	if sorted < total {
		t.Fatalf("sorting an input cannot get cheaper: %.2f vs %.2f", sorted, total)
	}

	// Two unordered inputs are not a merge candidate.
	left.Order = nil
	op, _, _ = ChooseJoin(JoinChoice{Left: left, Right: right, JoinSelectivity: 0.001, Key: "id"})
	if op == "MergeJoin" {
		t.Fatal("unordered inputs must not claim a merge join")
	}
}
