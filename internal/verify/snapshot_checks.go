// SPDX-License-Identifier: MIT
package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/event"
)

// SnapshotFailure describes one requested snapshot check that did not match
// the recorded bundle prefix.
type SnapshotFailure struct {
	Sequence int    `json:"sequence"`
	Detail   string `json:"detail"`
}

// String returns the stable one-line description used in text output and
// informational notes.
func (f SnapshotFailure) String() string {
	return fmt.Sprintf("snapshot_hash_mismatch at seq %d: %s", f.Sequence, f.Detail)
}

// SnapshotBundleHash reproduces the hash written by atb snapshot for the
// current bundle prefix.
func SnapshotBundleHash(records []bundle.Record) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, record := range records {
		if err := enc.Encode(record); err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

// VerifySnapshotHashes recomputes each atb.snapshot bundle_hash against the
// bundle state that existed immediately before that snapshot record.
func VerifySnapshotHashes(records []bundle.Record) []string {
	failures := VerifySnapshotHashesStructured(records)
	out := make([]string, 0, len(failures))
	for _, failure := range failures {
		out = append(out, failure.String())
	}
	return out
}

// VerifySnapshotHashesStructured recomputes each atb.snapshot bundle_hash
// against the bundle state that existed immediately before that snapshot
// record and returns sequence-bearing failures.
func VerifySnapshotHashesStructured(records []bundle.Record) []SnapshotFailure {
	failures := []SnapshotFailure{}

	for i, record := range records {
		if record.Event.Type != event.TypeSnapshot {
			continue
		}

		seq := record.Event.Sequence
		fields, ok := record.Event.Data.(map[string]any)
		if !ok {
			failures = append(failures, SnapshotFailure{
				Sequence: seq,
				Detail:   "snapshot data is not an object",
			})
			continue
		}

		recordedHash, _ := fields["bundle_hash"].(string)
		recordedHash = strings.TrimSpace(recordedHash)
		if recordedHash == "" {
			failures = append(failures, SnapshotFailure{
				Sequence: seq,
				Detail:   "bundle_hash missing",
			})
			continue
		}

		computedHash, err := SnapshotBundleHash(records[:i])
		if err != nil {
			failures = append(failures, SnapshotFailure{
				Sequence: seq,
				Detail:   fmt.Sprintf("recompute bundle hash: %v", err),
			})
			continue
		}
		if recordedHash != computedHash {
			failures = append(failures, SnapshotFailure{
				Sequence: seq,
				Detail:   "recorded bundle_hash does not match the recomputed prefix hash",
			})
		}
	}

	return failures
}
