package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/soft-cloud-dev/rirdb/pkg/manifest"
)

func TestAC001_DeterministicArtifactsAndIDs(t *testing.T) {
	prevFile := filepath.Join("..", "..", "testdata", "prev_snapshot.txt")
	currFile := filepath.Join("..", "..", "testdata", "curr_snapshot.txt")
	tmp := t.TempDir()
	out1 := filepath.Join(tmp, "run1")
	out2 := filepath.Join(tmp, "run2")

	for _, outDir := range []string{out1, out2} {
		if err := runDiff([]string{
			"--prev", prevFile,
			"--curr", currFile,
			"--prev-label", "rir-2026-12-05",
			"--curr-label", "rir-2026-12-06",
			"--out-dir", outDir,
		}); err != nil {
			t.Fatalf("runDiff (%s): %v", outDir, err)
		}
	}

	// Byte-identical artifacts across executions.
	for _, name := range []string{
		"changes.txt",
		"changes.txt.gz",
		"changes-semantic.txt",
		"changes-semantic.txt.gz",
		"changes-counts.txt",
	} {
		h1, _, err := manifest.HashFile(filepath.Join(out1, name))
		if err != nil {
			t.Fatal(err)
		}
		h2, _, err := manifest.HashFile(filepath.Join(out2, name))
		if err != nil {
			t.Fatal(err)
		}
		if h1 != h2 {
			t.Fatalf("AC-001 violation: %s differed across runs (%s != %s)", name, h1, h2)
		}
	}

	// Different execution timestamps/build_ids must still produce identical dataset_id and edition_id (A-01).
	currSum, _, err := manifest.HashFile(currFile)
	if err != nil {
		t.Fatal(err)
	}
	src1 := filepath.Join(tmp, "sources1.tsv")
	src2 := filepath.Join(tmp, "sources2.tsv")
	row1 := "rir_ripencc\trir_delegated\thttps://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest\tPRIMARY\tCURRENT\tVALID\t2026-12-06T00:00:00Z\t1765000000\t2026-12-06T03:17:01Z\t" + currSum + "\t7\t\t\tPUBLICATION_ALLOWED\tNRO public\tfalse\t\n"
	row2 := "rir_ripencc\trir_delegated\thttps://ftp.lacnic.net/pub/stats/ripencc/delegated-ripencc-extended-latest\tMIRROR\tCURRENT\tVALID\t2026-12-06T00:00:00Z\t1765000000\t2026-12-06T09:45:00Z\t" + currSum + "\t7\t\t\tPUBLICATION_ALLOWED\tNRO public\tfalse\t\n"
	if err := os.WriteFile(src1, []byte(row1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src2, []byte(row2), 0o644); err != nil {
		t.Fatal(err)
	}

	m1Path := filepath.Join(out1, "manifest.json")
	m2Path := filepath.Join(out2, "manifest.json")
	if err := runManifestBuild([]string{
		"--release-type", "rir",
		"--snapshot-id", "rir-2026-12-06",
		"--build-id", "exec-001",
		"--generated-at", "2026-12-06T03:17:10Z",
		"--sources-tsv", src1,
		"--artifact-dir", out1,
		"--artifacts", "changes.txt,changes.txt.gz,changes-semantic.txt,changes-semantic.txt.gz,changes-counts.txt",
		"--public",
		"--out", m1Path,
	}); err != nil {
		t.Fatalf("manifest build 1: %v", err)
	}
	if err := runManifestBuild([]string{
		"--release-type", "rir",
		"--snapshot-id", "rir-2026-12-06",
		"--build-id", "exec-002",
		"--generated-at", "2026-12-06T09:45:10Z",
		"--sources-tsv", src2,
		"--artifact-dir", out2,
		"--artifacts", "changes.txt,changes.txt.gz,changes-semantic.txt,changes-semantic.txt.gz,changes-counts.txt",
		"--public",
		"--out", m2Path,
	}); err != nil {
		t.Fatalf("manifest build 2: %v", err)
	}

	m1, err := manifest.ReadManifest(m1Path)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := manifest.ReadManifest(m2Path)
	if err != nil {
		t.Fatal(err)
	}
	if m1.DatasetID != m2.DatasetID || m1.EditionID != m2.EditionID {
		t.Fatalf("AC-001 / A-01 violation: IDs differed across runs: (%s,%s) vs (%s,%s)",
			m1.DatasetID, m1.EditionID, m2.DatasetID, m2.EditionID)
	}
	if err := runManifestVerify([]string{"--public", "--reject-stale", m1Path}); err != nil {
		t.Fatalf("manifest verify 1: %v", err)
	}
}

func TestAC012_LegacyRIRDBCompatibility(t *testing.T) {
	prevFile := filepath.Join("..", "..", "testdata", "prev_snapshot.txt")
	currFile := filepath.Join("..", "..", "testdata", "curr_snapshot.txt")
	outDir := t.TempDir()

	if err := runDiff([]string{
		"--prev", prevFile,
		"--curr", currFile,
		"--prev-label", "rir-2026-12-05",
		"--curr-label", "rir-2026-12-06",
		"--out-dir", outDir,
	}); err != nil {
		t.Fatalf("runDiff: %v", err)
	}

	rawBytes, err := os.ReadFile(filepath.Join(outDir, "changes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	raw := string(rawBytes)
	if !strings.HasPrefix(raw, "# previous=rir-2026-12-05\n# current=rir-2026-12-06\n# format=operation|registry|cc|type|start|value|date|status|opaque-id\n") {
		t.Fatalf("AC-012: legacy changes.txt header broken:\n%s", raw)
	}

	countsBytes, err := os.ReadFile(filepath.Join(outDir, "changes-counts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	counts := string(countsBytes)
	for _, key := range []string{
		"added=4\n",
		"removed=4\n",
		"added_ipv4=3\n",
		"removed_ipv4=2\n",
		"added_ipv6=0\n",
		"removed_ipv6=1\n",
		"added_asn=1\n",
		"removed_asn=1\n",
	} {
		if !strings.Contains(counts, key) {
			t.Fatalf("AC-012: legacy changes-counts.txt missing %q:\n%s", key, counts)
		}
	}
}

func TestAC013_RIRWorkflowDecoupledFromIntel(t *testing.T) {
	// Verify daily-release.yml publishes strictly rir-* releases and contains
	// zero dependencies on external intelligence sources (BGP, PeeringDB, cloud feeds, RDAP).
	wfPath := filepath.Join("..", "..", ".github", "workflows", "daily-release.yml")
	b, err := os.ReadFile(wfPath)
	if err != nil {
		t.Fatalf("read daily-release.yml: %v", err)
	}
	wf := string(b)
	if !strings.Contains(wf, "--release-type rir") {
		t.Fatal("AC-013: daily-release.yml must build --release-type rir")
	}
	for _, forbidden := range []string{"fetch-bgp", "peeringdb", "fetch-cloud", "intel-"} {
		if strings.Contains(strings.ToLower(wf), forbidden) {
			t.Fatalf("AC-013 violation: daily-release.yml must not depend on intelligence step %q", forbidden)
		}
	}
}
