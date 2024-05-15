package parallel_downloads

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func Test_ParallelDownloadsByUserResource_should_fetch_the_latest_download_summary(t *testing.T) {
	var err error

	userResource := uuid.New().String()

	oldestDownloadSummaryStartedAt := time.Date(2023, time.October, 1, 11, 30, 17, 0, time.UTC)
	_, err = downloadsTable.InitiateDownloadRecord(userResource, oldestDownloadSummaryStartedAt, []string{"1", "2"})
	assert.NoError(t, err)

	latestDownloadSummaryStartedAt := time.Date(2023, time.November, 1, 11, 30, 17, 123000000, time.UTC)

	_, err = downloadsTable.InitiateDownloadRecord(userResource, latestDownloadSummaryStartedAt, []string{"1", "2"})
	assert.NoError(t, err)

	actualLatestDownloadSummary, err := downloadsByUserResourceIndex.LatestDownloadSummary(userResource)
	assert.NoError(t, err)
	assert.NotNil(t, actualLatestDownloadSummary)

	expectedLatestDownloadSummary := NewDownloadSummaryRecord(
		userResource,
		2,
		latestDownloadSummaryStartedAt,
	)

	assert.Equal(t, expectedLatestDownloadSummary, *actualLatestDownloadSummary)
}

func Test_ParallelDownloadsByUserResource_should_return_nil_if_there_is_no_download_summary(t *testing.T) {
	var err error

	userResource := uuid.New().String()

	actualLatestDownloadSummary, err := downloadsByUserResourceIndex.LatestDownloadSummary(userResource)
	assert.NoError(t, err)
	assert.Nil(t, actualLatestDownloadSummary)
}
