package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresSessionStore persists user-scoped conversation sessions in PostgreSQL.
// Every query scopes strictly by (user_id, session_id) to prevent cross-user access.
type PostgresSessionStore struct {
	pool *pgxpool.Pool
}

// Compile-time check.
var _ SessionStore = (*PostgresSessionStore)(nil)

// NewPostgresSessionStore creates a PostgreSQL-backed SessionStore.
func NewPostgresSessionStore(pool *pgxpool.Pool) *PostgresSessionStore {
	return &PostgresSessionStore{pool: pool}
}

func (s *PostgresSessionStore) Get(ctx context.Context, userID, sessionID string) (*Session, bool, error) {
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)
	if userID == "" || sessionID == "" {
		return nil, false, nil
	}
	var raw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT state_json
		FROM agent_sessions
		WHERE user_id = $1 AND session_id = $2
	`, userID, sessionID).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.New("load agent session failed")
	}
	var sess Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return nil, false, errors.New("decode agent session failed")
	}
	// Defense in depth: ensure loaded payload matches caller identity.
	if sess.UserID != "" && sess.UserID != userID {
		return nil, false, nil
	}
	sess.UserID = userID
	sess.SessionID = sessionID
	return &sess, true, nil
}

func (s *PostgresSessionStore) Save(ctx context.Context, sess *Session) error {
	if sess == nil || strings.TrimSpace(sess.UserID) == "" || strings.TrimSpace(sess.SessionID) == "" {
		return errors.New("session user_id and session_id are required")
	}
	copySess := *sess
	copySess.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(&copySess)
	if err != nil {
		return errors.New("encode agent session failed")
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO agent_sessions (user_id, session_id, state_json, updated_at)
		VALUES ($1, $2, $3::jsonb, $4)
		ON CONFLICT (user_id, session_id) DO UPDATE SET
			state_json = EXCLUDED.state_json,
			updated_at = EXCLUDED.updated_at
	`, copySess.UserID, copySess.SessionID, string(raw), copySess.UpdatedAt)
	if err != nil {
		return errors.New("save agent session failed")
	}
	return nil
}

func (s *PostgresSessionStore) Delete(ctx context.Context, userID, sessionID string) error {
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)
	if userID == "" || sessionID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		DELETE FROM agent_sessions
		WHERE user_id = $1 AND session_id = $2
	`, userID, sessionID)
	if err != nil {
		return errors.New("delete agent session failed")
	}
	return nil
}
