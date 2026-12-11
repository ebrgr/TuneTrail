package webui

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// Only an artist or album page without its image asks for a background lookup (ISSUE-307).
func TestMediaRequestsMissingImage307(t *testing.T) {
	var asked []string
	h, err := NewHandler(pageStore(t), Options{RequestImage: func(kind string, id int32) {
		asked = append(asked, fmt.Sprintf("%s/%d", kind, id))
	}})
	require.NoError(t, err)
	for _, kind := range []string{"artist", "album", "track"} {
		require.Equal(t, 200, pageRequest(h, "/alpha/"+kind+"/1").Code)
	}
	require.Equal(t, []string{"artist/1", "album/1"}, asked)
}
