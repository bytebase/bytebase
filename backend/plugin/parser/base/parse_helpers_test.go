package base

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildPathAST(t *testing.T) {
	require.Nil(t, BuildPathAST(nil))
	require.Nil(t, BuildPathAST([]SelectorNode{}))

	single := BuildPathAST([]SelectorNode{NewItemSelector("email")})
	require.NotNil(t, single)
	s, err := single.String()
	require.NoError(t, err)
	require.Equal(t, "email", s)

	chain := BuildPathAST([]SelectorNode{
		NewItemSelector("user"),
		NewArraySelector("phones", 0),
		NewItemSelector("number"),
	})
	require.NotNil(t, chain)
	s, err = chain.String()
	require.NoError(t, err)
	require.Equal(t, "user.phones[0].number", s)
}
