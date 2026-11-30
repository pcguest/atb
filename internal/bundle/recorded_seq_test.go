// SPDX-License-Identifier: MIT
package bundle_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pcguest/atb/v2/internal/bundle"
)

// recordedSeqVectorsPath is the fixture shared with the Python and TypeScript
// SDK suites. It keeps the accepted recorded-sequence contract in one place:
// the recorded seq must be a JSON integer lexeme within the signed 53-bit
// range, and its value must equal the expected position.
const recordedSeqVectorsPath = "../../test/fixtures/recorded-sequence-vectors.json"

type recordedSeqVector struct {
	ID     string  `json:"id"`
	RawSeq *string `json:"raw_seq"`
}

type recordedSeqFixture struct {
	MaxAbsSeq int64               `json:"max_abs_seq"`
	Positive  []recordedSeqVector `json:"positive"`
	Negative  []recordedSeqVector `json:"negative"`
}

func loadRecordedSeqFixture(t *testing.T) recordedSeqFixture {
	t.Helper()
	data, err := os.ReadFile(recordedSeqVectorsPath)
	if err != nil {
		t.Fatalf("read recorded-seq vectors: %v", err)
	}
	var fixture recordedSeqFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode recorded-seq vectors: %v", err)
	}
	return fixture
}

// writeRecordedSeqBundle saves a valid manifest-first bundle and rewrites the
// second record's seq token. The stored hash is left as the hash of the event
// at the expected integer position, so any rejection is attributable to the
// recorded sequence value rather than to a hash mismatch.
func writeRecordedSeqBundle(t *testing.T, rawSeq *string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.atb")
	b, err := bundle.New()
	if err != nil {
		t.Fatalf("new bundle: %v", err)
	}
	if err := b.Append("ai.tool.exec", map[string]any{"ok": true}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := b.Save(context.Background(), path); err != nil {
		t.Fatalf("save bundle: %v", err)
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(encoded), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 records, got %d", len(lines))
	}
	original := lines[1]
	if !strings.Contains(original, `"seq":1`) {
		t.Fatalf("seq token not found in record: %s", original)
	}
	if rawSeq == nil {
		lines[1] = strings.Replace(original, `"seq":1,`, "", 1)
	} else {
		lines[1] = strings.Replace(original, `"seq":1`, `"seq":`+*rawSeq, 1)
	}
	if lines[1] == original && (rawSeq == nil || *rawSeq != "1") {
		t.Fatalf("recorded seq was not mutated: %s", original)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write mutated bundle: %v", err)
	}
	return path
}

func TestRecordedSequenceFixtureRange(t *testing.T) {
	fixture := loadRecordedSeqFixture(t)
	const want = int64(1)<<53 - 1
	if fixture.MaxAbsSeq != want {
		t.Fatalf("fixture max_abs_seq = %d, want %d", fixture.MaxAbsSeq, want)
	}
}

func TestRecordedSequencePositiveVectors(t *testing.T) {
	fixture := loadRecordedSeqFixture(t)
	for _, vector := range fixture.Positive {
		vector := vector
		t.Run(vector.ID, func(t *testing.T) {
			path := writeRecordedSeqBundle(t, vector.RawSeq)
			loaded, err := bundle.Load(context.Background(), path)
			if err != nil {
				t.Fatalf("load bundle: %v", err)
			}
			if err := loaded.Verify(); err != nil {
				t.Fatalf("verify bundle: %v", err)
			}
		})
	}
}

func TestRecordedSequenceNegativeVectors(t *testing.T) {
	fixture := loadRecordedSeqFixture(t)
	for _, vector := range fixture.Negative {
		vector := vector
		t.Run(vector.ID, func(t *testing.T) {
			path := writeRecordedSeqBundle(t, vector.RawSeq)
			loaded, err := bundle.Load(context.Background(), path)
			if err != nil {
				// The Go decoder rejects non-integer JSON lexemes such as
				// true and 1.0 while unmarshalling into the integer seq field.
				return
			}
			err = loaded.Verify()
			if err == nil {
				t.Fatalf("bundle with the recorded seq vector was accepted")
			}
			if !strings.Contains(err.Error(), "sequence mismatch") {
				t.Fatalf("expected sequence mismatch error, got %v", err)
			}
		})
	}
}
