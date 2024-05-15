package parallel_downloads

import (
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
)

type DownloadRecord struct {
	DownloadId       DownloadId    `dynamodbav:"download_id"`
	StartAt          zulu.DateTime `dynamodbav:"start_at"`
	LastDownloadedAt zulu.DateTime `dynamodbav:"last_downloaded_at"`
	Succeed          int           `dynamodbav:"succeed"`
	Failed           int           `dynamodbav:"failed"`
	Done             int           `dynamodbav:"done"`
	Pending          int           `dynamodbav:"pending"`
	Total            int           `dynamodbav:"total"`
}
