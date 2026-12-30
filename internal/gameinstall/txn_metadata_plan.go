// SPDX-License-Identifier: GPL-3.0-or-later
package gameinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
)

const txnMetadataPlanSchema = 1

// txnMetadataPlanMaxBytes bounds the replayable official metadata plan file.
// The plan lives beside the transaction journal so a large XML/manifest payload
// cannot push the journal over stateMaxBytes after blobs have already moved.
// It is larger than stateMaxBytes because valid raw ResList/lastdiff XML can
// each approach gameres' 8 MiB limit and JSON base64 expands them while the
// parsed manifest and synced tags are stored alongside.
const txnMetadataPlanMaxBytes = 64 << 20

type txnMetadataPlanFile struct {
	Schema int             `json:"schema"`
	Digest string          `json:"digest"`
	Update json.RawMessage `json:"update"`
}

func txnMetadataPlanName(j *txnJournal) string {
	return txnDir(j) + "/official-metadata.json"
}

func txnMetadataPlanTemp(j *txnJournal) string {
	return txnDir(j) + "/.official-metadata.tmp"
}

// txnWriteMetadataPlan persists the replayable metadata update before any blob
// is staged. The journal only records the marker and SHA-256 digest.
func txnWriteMetadataPlan(work *os.Root, j *txnJournal, update *OfficialMetadataUpdate) (string, error) {
	if work == nil || j == nil || update == nil {
		return "", ErrInvalidState
	}
	raw, err := json.Marshal(update)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	data, err := json.Marshal(txnMetadataPlanFile{Schema: txnMetadataPlanSchema, Digest: digest, Update: raw})
	if err != nil {
		return "", err
	}
	if len(data) > txnMetadataPlanMaxBytes {
		return "", ErrInvalidState
	}
	if err := txnSafe(work, txnDir(j), true); err != nil {
		return "", err
	}
	if err := work.MkdirAll(txnDir(j), 0o700); err != nil {
		return "", err
	}
	name := txnMetadataPlanName(j)
	if err := txnSafe(work, name, true); err != nil {
		return "", err
	}
	tmp := txnMetadataPlanTemp(j)
	if err := txnSafe(work, tmp, true); err != nil {
		return "", err
	}
	f, err := work.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = work.Remove(tmp)
		return "", err
	}
	if err := work.Rename(tmp, name); err != nil {
		_ = work.Remove(tmp)
		return "", err
	}
	dirs := map[string]bool{}
	addSyncDirAncestors(dirs, txnDir(j))
	delete(dirs, ".")
	if err := syncRootDirectories(work, dirs); err != nil {
		return "", err
	}
	return digest, nil
}

func txnReadMetadataPlan(work *os.Root, name string) ([]byte, error) {
	f, err := work.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > txnMetadataPlanMaxBytes {
		return nil, ErrInvalidState
	}
	data, err := io.ReadAll(io.LimitReader(f, txnMetadataPlanMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > txnMetadataPlanMaxBytes {
		return nil, ErrInvalidState
	}
	return data, nil
}

// txnLoadMetadataPlan validates the persisted plan against the journal digest,
// stored bytes and candidate identity. Missing or changed evidence fails closed.
func txnLoadMetadataPlan(work *os.Root, j *txnJournal) (*OfficialMetadataUpdate, error) {
	if work == nil || j == nil || j.Schema < txnJournalSchema || !j.OfficialMetadataPlan || j.OfficialMetadataDigest == "" {
		return nil, ErrInvalidState
	}
	name := txnMetadataPlanName(j)
	if err := txnSafe(work, name, false); err != nil {
		return nil, err
	}
	data, err := txnReadMetadataPlan(work, name)
	if err != nil {
		return nil, err
	}
	var plan txnMetadataPlanFile
	if err := stateDecodeJSON(data, &plan); err != nil {
		return nil, err
	}
	if plan.Schema != txnMetadataPlanSchema || plan.Digest != j.OfficialMetadataDigest || len(plan.Update) == 0 {
		return nil, ErrInvalidState
	}
	sum := sha256.Sum256(plan.Update)
	if hex.EncodeToString(sum[:]) != j.OfficialMetadataDigest {
		return nil, ErrInvalidState
	}
	var update OfficialMetadataUpdate
	if err := stateDecodeJSON(plan.Update, &update); err != nil {
		return nil, ErrInvalidState
	}
	if err := update.Validate(j.Candidate); err != nil {
		return nil, err
	}
	return &update, nil
}

// txnStagedUpdateMetadataPlanInvalid reports whether a staged schema-3 update
// advertises a metadata plan that is missing, corrupt, digest-mismatched, or
// invalid for the candidate. The base installation is still intact at this
// stage, so recovery rolls back instead of blocking forever on a plan that can
// never commit.
func txnStagedUpdateMetadataPlanInvalid(work *os.Root, j *txnJournal) bool {
	if work == nil || j == nil || j.Kind != "update" || j.Phase != "staged" || j.Schema < txnJournalSchema || !j.OfficialMetadataPlan {
		return false
	}
	_, err := txnLoadMetadataPlan(work, j)
	return err != nil
}

func txnDiscardMetadataPlan(work *os.Root, j *txnJournal) {
	if work == nil || j == nil {
		return
	}
	for _, name := range []string{txnMetadataPlanTemp(j), txnMetadataPlanName(j)} {
		if txnSafe(work, name, true) == nil {
			_ = work.Remove(name)
		}
	}
	_ = work.Remove(txnDir(j))
}
