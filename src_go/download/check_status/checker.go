package main

import (
	"encoding/json"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"go.uber.org/zap"
)

type DownloadStatusChecker struct {
	awsConfig                  *aws.Config
	downloadsTableName         string
	parallelDownloadsTableName string
}

func (checker *DownloadStatusChecker) Check(event *events.APIGatewayV2HTTPRequest) (responseEvent events.APIGatewayV2HTTPResponse, err error) {

	logger := logging.MustCreateZuluTimeLogger()
	logger = logger.With(zap.String("requestId", event.RequestContext.RequestID))
	defer logger.Sync()

	awsSession, err := session.NewSession(checker.awsConfig)
	if err != nil {
		logger.Panic("impossible to create an AWS session!", zap.Error(err))
	}

	dynamodbClient := dynamodb.New(awsSession)

	method := event.RequestContext.HTTP.Method
	path := event.RequestContext.HTTP.Path

	if path != "/api/faster/game" || method != "GET" {
		logger.Panic("downloading status checker is attached to a wrong route!")
	}

	downloadId, downloadIdExists := event.QueryStringParameters["downloadId"]
	if !downloadIdExists {
		err = api.ValidationError{
			Message: "query parameter downloadId is missing",
		}
		return
	}

	logger = logger.With(zap.String("downloadId", downloadId))

	fasterDownloadIdDetected := false
	if downloadIdPrefix := strings.Split(downloadId, "-")[0]; downloadIdPrefix == parallel_downloads.FasterDownloadIdPrefix {
		fasterDownloadIdDetected = true
	}

	logger = logger.With(zap.Bool("fasterDownload", fasterDownloadIdDetected))
	var downloadStatusResponse DownloadResultResponse

	if fasterDownloadIdDetected {
		parallelDownloadsTable := parallel_downloads.DownloadsTable{
			Name:           checker.parallelDownloadsTableName,
			DynamodbClient: dynamodbClient,
		}

		var downloadRecord *parallel_downloads.DownloadRecord

		downloadRecord, err = parallelDownloadsTable.GetDownloadRecord(downloadId)

		if err != nil {
			logger.Error("faild to get download record!", zap.Error(err))
			return
		}

		if downloadRecord == nil {
			logger.Error("no download record found!", zap.String("downloadId", downloadId))
			err = DownloadNotFound(downloadId)
			return
		}

		downloadStatusResponse = DownloadResultResponse{
			DownloadId:       downloadRecord.DownloadId.String(),
			StartAt:          downloadRecord.StartAt.ToTime(),
			LastDownloadedAt: downloadRecord.LastDownloadedAt.ToTime(),
			Failed:           downloadRecord.Failed,
			Succeed:          downloadRecord.Succeed,
			Done:             downloadRecord.Done,
			Pending:          downloadRecord.Pending,
			Total:            downloadRecord.Total,
		}

	} else {
		downloadsTable := downloads.DownloadsTable{
			Name:           checker.downloadsTableName,
			DynamodbClient: dynamodbClient,
		}

		var downloadRecord *downloads.DownloadRecord

		downloadRecord, err = downloadsTable.GetDownloadRecord(downloadId)

		if err != nil {
			logger.Error("faild to get download record!", zap.Error(err))
			return
		}

		if downloadRecord == nil {
			logger.Error("no download record found!", zap.String("downloadId", downloadId))
			err = DownloadNotFound(downloadId)
			return
		}

		downloadStatusResponse = DownloadResultResponse{
			DownloadId:       downloadRecord.DownloadId.String(),
			StartAt:          downloadRecord.StartAt.ToTime(),
			LastDownloadedAt: downloadRecord.LastDownloadedAt.ToTime(),
			Failed:           downloadRecord.Failed,
			Succeed:          downloadRecord.Succeed,
			Done:             downloadRecord.Done,
			Pending:          downloadRecord.Pending,
			Total:            downloadRecord.Total,
		}
	}

	responseBody, err := json.Marshal(downloadStatusResponse)
	if err != nil {
		logger.Error("faild to marshal download response", zap.Error(err))
		return
	}
	responseEvent = events.APIGatewayV2HTTPResponse{
		Body:       string(responseBody),
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
	}
	return
}
