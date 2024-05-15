package parallel_downloads

import "github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"

const DownloadArchiveSortKeyPrefix = "archive_month"

type DownloadArchiveRecord struct {
	DownloadId     DownloadId     `dynamodbav:"download_id"`
	Key            string         `dynamodbav:"key"`
	DownloadStatus DownloadStatus `dynamodbav:"download_status"`
	DownloadedAt   *zulu.DateTime `dynamodbav:"downloaded_at,omitempty"`
}

func NewDownloadArchiveRecord(downloadId DownloadId, archiveMonth string) DownloadArchiveRecord {
	return DownloadArchiveRecord{
		DownloadId:     downloadId,
		Key:            DownloadArchiveSortKeyPrefix + "#" + archiveMonth,
		DownloadStatus: DownloadPending,
	}
}

type DownloadStatus string

const (
	DownloadPending   DownloadStatus = "DOWNLOAD_PENDING"
	DownloadSucceeded DownloadStatus = "DOWNLOAD_SUCCEEDED"
	DownloadFailed    DownloadStatus = "DOWNLOAD_FAILED"
)
