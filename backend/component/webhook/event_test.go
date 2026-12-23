package webhook

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestNewIssue(t *testing.T) {
	t.Run("nil input", func(t *testing.T) {
		a := require.New(t)
		a.Nil(NewIssue(nil))
	})

	t.Run("basic fields", func(t *testing.T) {
		a := require.New(t)
		msg := &store.IssueMessage{
			UID:          42,
			Title:        "Add index to users table",
			Description:  "We need a B-tree index",
			CreatorEmail: "alice@example.com",
			Payload:      &storepb.Issue{},
		}
		got := NewIssue(msg)
		a.Equal(int64(42), got.UID)
		a.Equal("Add index to users table", got.Title)
		a.Equal("We need a B-tree index", got.Description)
		a.Equal("alice@example.com", got.CreatorEmail)
	})

	t.Run("nil payload", func(t *testing.T) {
		a := require.New(t)
		msg := &store.IssueMessage{
			UID:   1,
			Title: "test",
		}
		got := NewIssue(msg)
		a.NotNil(got)
	})
}

func TestNewProject(t *testing.T) {
	a := require.New(t)
	msg := &store.ProjectMessage{
		ResourceID: "my-project",
		Workspace:  "ws-001",
		Title:      "My Project",
	}
	got := NewProject(msg)
	a.Equal("my-project", got.ResourceID)
	a.Equal("ws-001", got.Workspace)
	a.Equal("My Project", got.Title)
}

func TestNewRollout(t *testing.T) {
	a := require.New(t)
	msg := &store.PlanMessage{
		UID:  99,
		Name: "Deploy v2.0",
	}
	got := NewRollout(msg)
	a.Equal(99, got.UID)
	a.Equal("Deploy v2.0", got.Title)
}
