package incident

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
)

func TestStatusDependsOnRecovery(t *testing.T) {
	entry := Incident{StartedAt: time.Now().UTC()}
	require.Equal(t, "open", entry.Status())
	entry.AcknowledgedBy = new(int64(7))
	require.Equal(t, "open", entry.Status())
	entry.ResolvedAt = new(entry.StartedAt.Add(time.Minute))
	require.Equal(t, "resolved", entry.Status())
	entry.AcknowledgedBy = nil
	require.Equal(t, "resolved", entry.Status())
}

func TestListRejectsInvalidSession(t *testing.T) {
	service := NewService(nil)
	for _, actor := range []auth.Session{
		{},
		{Role: auth.RoleAdmin},
		{UserID: 1, Role: "unknown"},
	} {
		_, _, err := service.List(t.Context(), actor, Filter{Page: 1, PageSize: 20})
		require.ErrorIs(t, err, auth.ErrForbidden)
	}
}
