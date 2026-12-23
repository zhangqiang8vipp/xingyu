package mcp

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	conversationAnnouncementMaxRunes = 1000
	conversationDescriptionMaxRunes  = 500
	conversationAvatarURLMaxRunes    = 500
	conversationModelMaxRunes        = 64
	conversationSlowModeMaxSeconds   = 300
)

// conversationSettingsUpdate is the validated form of an update_settings request: each field
// carries a Has* flag so "leave unchanged" stays distinct from an explicit zero value (empty
// string / false / 0), mirroring the pointer semantics of REST PATCH /api/v1/conversations/{id}.
type conversationSettingsUpdate struct {
	HasAnnouncement bool
	Announcement    string
	HasDescription  bool
	Description     string
	HasAvatarURL    bool
	AvatarURL       string
	HasModel        bool
	Model           string
	HasAutoDigest   bool
	AutoDigest      bool
	MuteSet         bool
	MutedAll        bool
	MutedAllUntil   string
	HasSlowMode     bool
	SlowModeSeconds int
	HasArchived     bool
	Archived        bool
}

// empty reports whether no setting was supplied.
func (u *conversationSettingsUpdate) empty() bool {
	return !u.HasAnnouncement && !u.HasDescription && !u.HasAvatarURL && !u.HasModel &&
		!u.HasAutoDigest && !u.MuteSet && !u.HasSlowMode && !u.HasArchived
}

// parseConversationSettingsInput validates update_settings arguments without touching the
// database so malformed calls fail with a deterministic 400 even when the DB is unavailable.
// Field rules mirror the REST group settings handler: announcement <=1000 runes, description
// <=500, avatar_url http(s) <=500, model printable ASCII without spaces <=64 (empty clears it),
// slow_mode_seconds 0..300, muted_all_until an RFC3339 timestamp in the future, and at least one
// setting must be present.
func parseConversationSettingsInput(announcement, description, avatarURL, model *string, autoDigest, mutedAll *bool, mutedAllUntil *string, slowMode *int, archived *bool) (*conversationSettingsUpdate, error) {
	u := &conversationSettingsUpdate{}
	if announcement != nil {
		u.HasAnnouncement = true
		u.Announcement = strings.TrimSpace(*announcement)
		if utf8.RuneCountInString(u.Announcement) > conversationAnnouncementMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "announcement too long", nil)
		}
	}
	if description != nil {
		u.HasDescription = true
		u.Description = strings.TrimSpace(*description)
		if utf8.RuneCountInString(u.Description) > conversationDescriptionMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "description too long", nil)
		}
	}
	if avatarURL != nil {
		u.HasAvatarURL = true
		u.AvatarURL = strings.TrimSpace(*avatarURL)
		if utf8.RuneCountInString(u.AvatarURL) > conversationAvatarURLMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url too long", nil)
		}
		if u.AvatarURL != "" {
			parsed, err := url.Parse(u.AvatarURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url must be an http(s) URL", nil)
			}
		}
	}
	if model != nil {
		u.HasModel = true
		u.Model = strings.TrimSpace(*model)
		if utf8.RuneCountInString(u.Model) > conversationModelMaxRunes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be at most 64 characters", nil)
		}
		for _, r := range u.Model {
			if r < 0x21 || r > 0x7e {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "model must be printable ASCII without spaces", nil)
			}
		}
	}
	if autoDigest != nil {
		u.HasAutoDigest = true
		u.AutoDigest = *autoDigest
	}
	if slowMode != nil {
		if *slowMode < 0 || *slowMode > conversationSlowModeMaxSeconds {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slow_mode_seconds must be between 0 and 300", nil)
		}
		u.HasSlowMode = true
		u.SlowModeSeconds = *slowMode
	}
	var parsedUntil *time.Time
	if mutedAllUntil != nil {
		if v := strings.TrimSpace(*mutedAllUntil); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all_until must be RFC3339", nil)
			}
			if !t.After(time.Now()) {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all_until must be in the future", nil)
			}
			parsedUntil = &t
		}
	}
	if mutedAll != nil || mutedAllUntil != nil {
		u.MuteSet = true
		if mutedAll != nil {
			u.MutedAll = *mutedAll
		} else {
			u.MutedAll = true
		}
		if u.MutedAll && parsedUntil != nil {
			u.MutedAllUntil = parsedUntil.UTC().Format(time.RFC3339)
		}
	}
	if archived != nil {
		u.HasArchived = true
		u.Archived = *archived
	}
	if u.empty() {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "announcement, description, avatar_url, model, auto_digest, muted_all, muted_all_until, slow_mode_seconds, or archived is required", nil)
	}
	return u, nil
}

// checkConversationSettingsKind rejects settings that only make sense on group conversations.
// The order matches the REST handler so error messages stay identical.
func checkConversationSettingsKind(kind string, u *conversationSettingsUpdate) error {
	if kind == "group" {
		return nil
	}
	switch {
	case u.MuteSet:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_all is only supported for group conversations", nil)
	case u.HasSlowMode:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slow_mode_seconds is only supported for group conversations", nil)
	case u.HasArchived:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "archived is only supported for group conversations", nil)
	case u.HasDescription:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "description is only supported for group conversations", nil)
	case u.HasAvatarURL:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "avatar_url is only supported for group conversations", nil)
	}
	return nil
}

// settingsDetail returns the audit/SSE/response view of the settings that were actually changed.
func (u *conversationSettingsUpdate) settingsDetail() map[string]any {
	detail := map[string]any{}
	if u.HasAutoDigest {
		detail["auto_digest"] = u.AutoDigest
	}
	if u.HasAnnouncement {
		detail["announcement"] = u.Announcement
	}
	if u.HasDescription {
		detail["description"] = u.Description
	}
	if u.HasAvatarURL {
		detail["avatar_url"] = u.AvatarURL
	}
	if u.HasModel {
		detail["model"] = u.Model
	}
	if u.MuteSet {
		detail["muted_all"] = u.MutedAll
		if u.MutedAll && u.MutedAllUntil != "" {
			detail["muted_all_until"] = u.MutedAllUntil
		} else {
			detail["muted_all_until"] = ""
		}
	}
	if u.HasSlowMode {
		detail["slow_mode_seconds"] = u.SlowModeSeconds
	}
	if u.HasArchived {
		detail["archived"] = u.Archived
	}
	return detail
}

// conversationManageUpdateSettings applies group/channel settings the same way REST
// PATCH /api/v1/conversations/{id} does: on a group the caller (human principal or from_agent
// role) must be owner/admin; on a DM any member may set auto_digest/model/announcement while
// group-only settings are rejected with 400. Updates are written in one transaction, audited as
// conversation.updated, and broadcast as SSE conversation.updated (plus lifecycle webhook).
func (s *Server) conversationManageUpdateSettings(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, upd *conversationSettingsUpdate) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var (
		target conversationManageTarget
		detail map[string]any
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind == "group" && conversationRoleRank(t.Role) < conversationRoleRank("admin") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can edit group settings", nil)
		}
		if kerr := checkConversationSettingsKind(t.Kind, upd); kerr != nil {
			return kerr
		}
		if upd.HasAutoDigest {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('auto_digest', $3::boolean)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.AutoDigest); err != nil {
				return err
			}
		}
		if upd.HasAnnouncement {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('announcement', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.Announcement); err != nil {
				return err
			}
		}
		if upd.HasDescription {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('description', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.Description); err != nil {
				return err
			}
		}
		if upd.HasAvatarURL {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('avatar_url', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.AvatarURL); err != nil {
				return err
			}
		}
		if upd.HasModel {
			if upd.Model == "" {
				if _, err := tx.Exec(ctx, `
					UPDATE agent_conversations
					SET metadata = COALESCE(metadata, '{}'::jsonb) - 'model'
					WHERE tenant_id = $1 AND id = $2
				`, pc.TenantID, convID); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('model', $3::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.Model); err != nil {
				return err
			}
		}
		if upd.MuteSet {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('muted_all', $3::boolean, 'muted_all_until', $4::text)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.MutedAll, upd.MutedAllUntil); err != nil {
				return err
			}
		}
		if upd.HasSlowMode {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('slow_mode_seconds', $3::int)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.SlowModeSeconds); err != nil {
				return err
			}
		}
		if upd.HasArchived {
			if _, err := tx.Exec(ctx, `
				UPDATE agent_conversations
				SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('archived', $3::boolean, 'archived_at', CASE WHEN $3::boolean THEN NOW()::text ELSE '' END)
				WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, convID, upd.Archived); err != nil {
				return err
			}
		}
		detail = upd.settingsDetail()
		audit := make(map[string]any, len(detail)+1)
		for k, v := range detail {
			audit[k] = v
		}
		audit["via"] = "mcp"
		recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.updated", "conversation", convID.String(), audit)
		return nil
	})
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"conversation_id": convID.String()}
	out := map[string]any{"conversation_id": convID.String(), "room": target.Room, "via": "mcp"}
	for k, v := range detail {
		payload[k] = v
		out[k] = v
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", payload)
	return out, nil
}
