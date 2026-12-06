package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/soft-cloud-dev/rirdb/pkg/allocation"
	"github.com/soft-cloud-dev/rirdb/pkg/diff"
	"github.com/soft-cloud-dev/rirdb/pkg/manifest"
	"github.com/soft-cloud-dev/rirdb/pkg/specialpurpose"
	"github.com/soft-cloud-dev/rirdb/pkg/taxonomy"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "diff":
		err = runDiff(os.Args[2:])
	case "manifest":
		err = runManifest(os.Args[2:])
	case "special":
		err = runSpecial(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "rirdb: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage: rirdb <command> [flags]

Commands:
  diff        Compute raw, semantic (ALLOCATION/METADATA/IDENTIFIER), and coverage RIR diff
  manifest    Build or verify manifest-v1 provenance, publication gates, and artifact SHA-256
  special     Inspect IP addresses against IANA RFC 6890 special-purpose and multicast registries`)
}

func runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	prevPath := fs.String("prev", "", "previous delegated snapshot (.txt or .txt.gz)")
	currPath := fs.String("curr", "", "current delegated snapshot (.txt or .txt.gz)")
	prevLabel := fs.String("prev-label", "previous", "previous snapshot label")
	currLabel := fs.String("curr-label", "current", "current snapshot label")
	outDir := fs.String("out-dir", "dist", "output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *prevPath == "" || *currPath == "" {
		return errors.New("diff requires --prev and --curr")
	}

	prevRecs, err := allocation.ReadFile(*prevPath, *prevLabel)
	if err != nil {
		return fmt.Errorf("read previous snapshot: %w", err)
	}
	currRecs, err := allocation.ReadFile(*currPath, *currLabel)
	if err != nil {
		return fmt.Errorf("read current snapshot: %w", err)
	}

	res := diff.Compute(prevRecs, currRecs)
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}

	rawPath := filepath.Join(*outDir, "changes.txt")
	if err := writeTextAndGzip(rawPath, func(w io.Writer) error {
		return res.WriteRawChanges(w, *prevLabel, *currLabel)
	}); err != nil {
		return err
	}

	semPath := filepath.Join(*outDir, "changes-semantic.txt")
	if err := writeTextAndGzip(semPath, func(w io.Writer) error {
		return res.WriteSemanticChanges(w, *prevLabel, *currLabel)
	}); err != nil {
		return err
	}

	countsPath := filepath.Join(*outDir, "changes-counts.txt")
	f, err := os.Create(countsPath)
	if err != nil {
		return err
	}
	if err := res.WriteCounts(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func writeTextAndGzip(plainPath string, writeFn func(io.Writer) error) error {
	pf, err := os.Create(plainPath)
	if err != nil {
		return err
	}
	gzf, err := os.Create(plainPath + ".gz")
	if err != nil {
		pf.Close()
		return err
	}
	gzw, err := gzip.NewWriterLevel(gzf, gzip.BestCompression)
	if err != nil {
		pf.Close()
		gzf.Close()
		return err
	}
	// Deterministic gzip header matching `gzip -n -9`.
	gzw.Header.ModTime = time.Time{}
	gzw.Header.Name = ""
	gzw.Header.OS = 255

	mw := io.MultiWriter(pf, gzw)
	if err := writeFn(mw); err != nil {
		gzw.Close()
		gzf.Close()
		pf.Close()
		return err
	}
	if err := gzw.Close(); err != nil {
		gzf.Close()
		pf.Close()
		return err
	}
	if err := gzf.Close(); err != nil {
		pf.Close()
		return err
	}
	return pf.Close()
}

func runManifest(args []string) error {
	if len(args) < 1 {
		return errors.New("manifest requires subcommand: build or verify")
	}
	switch args[0] {
	case "build":
		return runManifestBuild(args[1:])
	case "verify":
		return runManifestVerify(args[1:])
	default:
		return fmt.Errorf("unknown manifest subcommand %q", args[0])
	}
}

func runManifestBuild(args []string) error {
	fs := flag.NewFlagSet("manifest build", flag.ContinueOnError)
	releaseType := fs.String("release-type", "rir", "release type: rir or intel")
	snapshotID := fs.String("snapshot-id", "", "release snapshot ID (for intel releases, omit and pass --day to derive immutable intel-YYYY-MM-DD-<prefix>)")
	day := fs.String("day", "", "UTC date YYYY-MM-DD used to format immutable intel edition tag when --snapshot-id is omitted")
	buildID := fs.String("build-id", "", "unique execution build identifier (default: derived from timestamp)")
	generatedAt := fs.String("generated-at", "", "UTC RFC3339 execution timestamp (default: now UTC)")
	rulesetVersion := fs.String("ruleset-version", "", "ruleset semantic version (required for intel releases)")
	baseRIR := fs.String("base-rir-snapshot", "", "base rir-* snapshot ID (required for intel releases)")
	sourcesTSV := fs.String("sources-tsv", "", "TSV file containing per-source provenance rows")
	artifactDir := fs.String("artifact-dir", "dist", "directory containing release artifacts")
	artifactsCSV := fs.String("artifacts", "", "comma-separated list of artifact basenames to hash")
	enforcePublic := fs.Bool("public", false, "enforce A-06 PUBLICATION_ALLOWED on all sources before writing manifest")
	outPath := fs.String("out", "dist/manifest.json", "output manifest.json path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	now := time.Now().UTC()
	genAt := *generatedAt
	if genAt == "" {
		genAt = now.Format(time.RFC3339)
	}
	bID := *buildID
	if bID == "" {
		bID = fmt.Sprintf("build-%d", now.UnixNano())
	}

	sources, err := readSourcesTSV(*sourcesTSV)
	if err != nil {
		return err
	}

	var artifacts []manifest.ArtifactEntry
	for _, rawName := range strings.Split(*artifactsCSV, ",") {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		sum, size, err := manifest.HashFile(filepath.Join(*artifactDir, name))
		if err != nil {
			return fmt.Errorf("hash artifact %s: %w", name, err)
		}
		artifacts = append(artifacts, manifest.ArtifactEntry{
			Name:   name,
			SHA256: sum,
			Bytes:  size,
		})
	}

	m := &manifest.Manifest{
		SchemaVersion:   manifest.CurrentSchemaVersion,
		ReleaseType:     manifest.ReleaseType(*releaseType),
		SnapshotID:      *snapshotID,
		RulesetVersion:  *rulesetVersion,
		BaseRIRSnapshot: *baseRIR,
		Execution: manifest.ExecutionMetadata{
			BuildID:     bID,
			GeneratedAt: genAt,
		},
		Sources:   sources,
		Artifacts: artifacts,
	}

	if err := m.Finalize(); err != nil {
		return err
	}
	if m.ReleaseType == manifest.ReleaseIntel && m.SnapshotID == "" && *day != "" {
		tag, err := manifest.FormatIntelEditionTag(*day, m.EditionID)
		if err != nil {
			return err
		}
		m.SnapshotID = tag
	}

	if *enforcePublic {
		if err := m.ValidateForPublication(manifest.TargetPublic); err != nil {
			return err
		}
	}

	data, err := m.MarshalCanonical()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(*outPath, data, 0o644)
}

// readSourcesTSV parses 16-column tab-separated provenance lines written by ingestion scripts:
// 0:source_id 1:kind 2:url 3:acquisition_mode 4:freshness 5:validation
// 6:observed_at 7:upstream_serial 8:fetched_at 9:sha256 10:record_count
// 11:stale_reason 12:original_snapshot_id 13:publication_status
// 14:license_terms 15:attribution_required 16:attribution_notice
func readSourcesTSV(path string) ([]manifest.SourceProvenance, error) {
	if path == "" {
		return nil, errors.New("--sources-tsv is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var sources []manifest.SourceProvenance
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 14 {
			return nil, fmt.Errorf("sources TSV line %d: expected at least 14 tab-separated columns, got %d", lineNo, len(cols))
		}
		count, err := strconv.ParseInt(cols[10], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("sources TSV line %d: invalid record_count %q: %w", lineNo, cols[10], err)
		}
		col := func(i int) string {
			if i < len(cols) {
				return cols[i]
			}
			return ""
		}

		sources = append(sources, manifest.SourceProvenance{
			SourceID:            col(0),
			Kind:                col(1),
			URL:                 col(2),
			AcquisitionMode:     manifest.AcquisitionMode(col(3)),
			Freshness:           manifest.Freshness(col(4)),
			Validation:          manifest.ValidationStatus(col(5)),
			ObservedAt:          col(6),
			UpstreamSerial:      col(7),
			FetchedAt:           col(8),
			SHA256:              col(9),
			RecordCount:         count,
			StaleReason:         col(11),
			OriginalSnapshotID:  col(12),
			PublicationStatus:   manifest.PublicationStatus(col(13)),
			LicenseTerms:        col(14),
			AttributionRequired: col(15) == "true",
			AttributionNotice:   col(16),
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return sources, nil
}

func runManifestVerify(args []string) error {
	fs := flag.NewFlagSet("manifest verify", flag.ContinueOnError)
	artifactDir := fs.String("artifact-dir", "", "directory containing artifacts (default: manifest directory)")
	rejectStale := fs.Bool("reject-stale", false, "fail verification if any source is stale or cached")
	enforcePublic := fs.Bool("public", false, "enforce A-06 PUBLICATION_ALLOWED on all sources")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("manifest verify requires <manifest.json>")
	}
	manifestPath := fs.Arg(0)
	m, err := manifest.ReadManifest(manifestPath)
	if err != nil {
		return err
	}
	if *enforcePublic {
		if err := m.ValidateForPublication(manifest.TargetPublic); err != nil {
			return err
		}
	}
	if *rejectStale && m.HasStaleSource {
		return errors.New("manifest contains stale or cached source(s) and --reject-stale is set")
	}
	dir := *artifactDir
	if dir == "" {
		dir = filepath.Dir(manifestPath)
	}
	return m.VerifyArtifacts(dir)
}

func runSpecial(args []string) error {
	fs := flag.NewFlagSet("special", flag.ContinueOnError)
	rulesetVersion := fs.String("ruleset-version", "0.1.0", "ruleset version tag")
	snapshotID := fs.String("snapshot-id", "local", "snapshot ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("special requires at least one IP address")
	}
	policy := specialpurpose.DefaultShortCircuitPolicy()
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	for _, raw := range fs.Args() {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return fmt.Errorf("parse IP %q: %w", raw, err)
		}
		insp := specialpurpose.Inspect(addr)
		rec := taxonomy.NewAddressInspectionRecord(addr, insp, policy, taxonomy.RoutingUnknown, *rulesetVersion, *snapshotID)
		if err := enc.Encode(rec); err != nil {
			return err
		}
	}
	return nil
}
