package mongodb

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetQueryTypeSeam(t *testing.T) {
	require.Equal(t, base.SelectInfoSchema, getQueryType(`db.users.getIndexes()`))
	// A statement that fails to parse keeps the classifier's DML answer.
	require.Equal(t, base.DML, getQueryType(`db.users.find({`))
}
