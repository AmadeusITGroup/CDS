package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amadeusitgroup/cds/internal/api/v1/cdspb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeploymentStoreListEmptyWhenNoDir(t *testing.T) {
	store := deploymentStore{dir: t.TempDir() + "/missing"}
	reqs, err := store.list()
	require.NoError(t, err)
	assert.Empty(t, reqs)
}

func TestDeploymentStoreListReturnsRecorded(t *testing.T) {
	store := deploymentStore{dir: t.TempDir()}
	require.NoError(t, store.save(&cdspb.DeployContainerRequest{ContainerName: "dev-a", ProjectName: "p"}))
	require.NoError(t, store.save(&cdspb.DeployContainerRequest{ContainerName: "dev-b", ProjectName: "p"}))

	reqs, err := store.list()
	require.NoError(t, err)
	names := []string{}
	for _, r := range reqs {
		names = append(names, r.GetContainerName())
	}
	assert.ElementsMatch(t, []string{"dev-a", "dev-b"}, names)
}

// list follows record order, not name order, so "first recorded wins" holds
// for the mirror merge on a rebuild (CDS-117).
func TestDeploymentStoreListInRecordOrder(t *testing.T) {
	store := deploymentStore{dir: t.TempDir()}
	require.NoError(t, store.save(&cdspb.DeployContainerRequest{ContainerName: "dev-r", ProjectName: "p"}))
	require.NoError(t, store.save(&cdspb.DeployContainerRequest{ContainerName: "dev-b", ProjectName: "p"}))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(store.dir, "dev-r.json"), old, old))

	reqs, err := store.list()
	require.NoError(t, err)
	require.Len(t, reqs, 2)
	assert.Equal(t, "dev-r", reqs[0].GetContainerName())
	assert.Equal(t, "dev-b", reqs[1].GetContainerName())
}
