package vector

import "testing"

func TestHNSWIterativeScanMode(t *testing.T) {
	cases := map[string]string{
		"":               IterativeScanRelaxed,
		"relaxed_order":  IterativeScanRelaxed,
		" STRICT_ORDER ": IterativeScanStrict,
		"off":            IterativeScanOff,
		"false":          IterativeScanOff,
		"bogus":          IterativeScanRelaxed,
	}
	for raw, want := range cases {
		t.Setenv(EnvHNSWIterativeScan, raw)
		if got := HNSWIterativeScanMode(); got != want {
			t.Errorf("mode(%q)=%q, want %q", raw, got, want)
		}
	}
}

func TestHNSWSettingsSQL(t *testing.T) {
	cases := []struct {
		ef        int
		iterative string
		want      string
	}{
		{0, IterativeScanOff, ""},
		{40, IterativeScanOff, "SET LOCAL hnsw.ef_search = 40"},
		{40, IterativeScanRelaxed, "SET LOCAL hnsw.ef_search = 40; SAVEPOINT aranea_hnsw_iterative_scan; " +
			"SET LOCAL hnsw.iterative_scan = relaxed_order; RELEASE SAVEPOINT aranea_hnsw_iterative_scan"},
		{0, IterativeScanStrict, "SAVEPOINT aranea_hnsw_iterative_scan; " +
			"SET LOCAL hnsw.iterative_scan = strict_order; RELEASE SAVEPOINT aranea_hnsw_iterative_scan"},
		// 只接受常量值，其余一律不拼进 SQL。
		{0, "relaxed_order; DROP TABLE x", ""},
	}
	for _, c := range cases {
		if got := hnswSettingsSQL(c.ef, c.iterative); got != c.want {
			t.Errorf("hnswSettingsSQL(%d,%q)=%q, want %q", c.ef, c.iterative, got, c.want)
		}
	}
}
