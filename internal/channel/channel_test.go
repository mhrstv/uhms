package channel

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
)

func TestWebhookChanges(t *testing.T) {
	initial := AlertChannel{ID: 1, OwnerID: 7, Type: "webhook", URL: "https://example.org/hook?token=AaB", Enabled: true}
	disabled, err := initial.withChanges(Changes{Enabled: new(false)})
	require.NoError(t, err)
	require.False(t, disabled.Enabled)
	require.Equal(t, initial.URL, disabled.URL)

	const prefix = "https://example.org/"
	longURL := prefix + strings.Repeat("a", 512-len(prefix))
	changed, err := disabled.withChanges(Changes{URL: &longURL})
	require.NoError(t, err)
	require.Equal(t, longURL, changed.URL)
	require.False(t, changed.Enabled)
	require.Equal(t, initial.OwnerID, changed.OwnerID)
	require.Equal(t, initial.Type, changed.Type)
	for _, invalid := range []string{
		"", longURL + "a", "file:///etc/hosts", "/relative", "https://", "https://name:secret@example.org/hook",
		"https://example.org/hook#fragment", "https://example.org:65536/hook", "https://invalid host/",
	} {
		_, err := initial.withChanges(Changes{URL: &invalid})
		require.ErrorIs(t, err, ErrInvalidURL)
	}
}

func TestChannelSession(t *testing.T) {
	s := NewService(nil)
	for _, actor := range []auth.Session{{}, {Role: auth.RoleAdmin}, {UserID: 1, Role: "unknown"}} {
		_, err := s.Create(t.Context(), actor, Changes{URL: new("https://example.org")})
		require.ErrorIs(t, err, auth.ErrForbidden)
		_, _, err = s.List(t.Context(), actor, 1, 20)
		require.ErrorIs(t, err, auth.ErrForbidden)
	}
}
