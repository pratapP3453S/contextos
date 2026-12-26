package store

import (
	"context"
	"time"
)

// PatchRecord mirrors a row in patches.
type PatchRecord struct {
	ID               string
	MessageID        string
	UnifiedDiff      string
	TargetFilesJSON  string
	VerifyStatus     string
	VerifyErrorsJSON string
	UserDecision     string
	CommittedSHA     string
	CreatedAt        int64
	DecidedAt        int64
}

// SavePatch inserts a patch row and returns its ID.
func (d *DB) SavePatch(ctx context.Context, p PatchRecord) (string, error) {
	if p.ID == "" {
		p.ID = NewID()
	}
	if p.TargetFilesJSON == "" {
		p.TargetFilesJSON = "[]"
	}
	if p.VerifyStatus == "" {
		p.VerifyStatus = "pending"
	}
	if p.VerifyErrorsJSON == "" {
		p.VerifyErrorsJSON = "[]"
	}
	if p.UserDecision == "" {
		p.UserDecision = "pending"
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = time.Now().UnixMilli()
	}
	var decided any
	if p.DecidedAt != 0 {
		decided = p.DecidedAt
	}
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO patches(id, message_id, unified_diff, target_files_json, verify_status, verify_errors_json, user_decision, committed_sha, created_at, decided_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.MessageID, p.UnifiedDiff, p.TargetFilesJSON, p.VerifyStatus, p.VerifyErrorsJSON, p.UserDecision, nullStr(p.CommittedSHA), p.CreatedAt, decided)
	return p.ID, err
}

// UpdatePatchDecision sets user_decision to applied or rejected and decided_at.
func (d *DB) UpdatePatchDecision(ctx context.Context, id, decision string) error {
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE patches SET user_decision = ?, decided_at = ? WHERE id = ?`,
		decision, time.Now().UnixMilli(), id)
	return err
}

// LinkLatestAppliedPatchToCommit links the newest applied, unlinked patch to sha.
func (d *DB) LinkLatestAppliedPatchToCommit(ctx context.Context, sha string) error {
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE patches SET committed_sha = ?
		 WHERE id = (SELECT id FROM patches WHERE user_decision = 'applied' AND committed_sha IS NULL ORDER BY created_at DESC LIMIT 1)`,
		sha)
	return err
}
