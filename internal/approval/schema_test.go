package approval

import "testing"

func TestCheckSchema(t *testing.T) {
	dir := t.TempDir()
	if CheckSchema(dir, 1, "csv.v1") == nil {
		t.Fatal("no approval accepted")
	}
	for id, a := range map[int64]Approval{1: {Schema: "csv.v1"}, 2: {}} {
		if err := Save(dir, id, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckSchema(dir, 1, "csv.v1"); err != nil {
		t.Fatal(err)
	}
	for _, metadata := range []string{"bytes.v1", "", "junk"} {
		if CheckSchema(dir, 1, metadata) == nil {
			t.Errorf("metadata %q accepted", metadata)
		}
	}
	if CheckSchema(dir, 2, "csv.v1") == nil {
		t.Fatal("approval without a schema accepted")
	}
}

func TestSchema(t *testing.T) {
	if got, err := Schema("csv.v1", ""); err != nil || got != "csv.v1" {
		t.Fatal(got, err)
	}
	if got, err := Schema("csv.v1", "csv.v1"); err != nil || got != "csv.v1" {
		t.Fatal(got, err)
	}
	if _, err := Schema("bytes.v1", "csv.v1"); err == nil {
		t.Fatal("mismatch accepted")
	}
}
