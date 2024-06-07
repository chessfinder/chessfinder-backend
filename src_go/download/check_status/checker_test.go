package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func Test_Checker_should_return_download_task_status_if_there_is_a_task_for_the_given_faster_download_id(t *testing.T) {
	var err error
	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	startedAtZulu := zulu.DateTimeFromTime(startAt)

	downloadId := parallel_downloads.NewDownloadId(userResource, startedAtZulu)

	dowloadSummary := parallel_downloads.NewDownloadSummaryRecord(userResource, 4, startAt)
	err = persistDownloadSummaryRecord(dowloadSummary)
	assert.NoError(t, err)

	firstDownloadArchive := parallel_downloads.NewDownloadArchiveRecord(downloadId, "2023/10")
	err = persistDownloadArchiveRecord(firstDownloadArchive)
	assert.NoError(t, err)

	secondDownloadArchive := parallel_downloads.NewDownloadArchiveRecord(downloadId, "2023/11")
	secondDownloadArchive.DownloadStatus = parallel_downloads.DownloadSucceeded
	secondDownloadArchiveDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 5, 19, 45, 17, 321000000, time.UTC))
	secondDownloadArchive.DownloadedAt = &secondDownloadArchiveDownloadedAt
	err = persistDownloadArchiveRecord(secondDownloadArchive)
	assert.NoError(t, err)

	thirdDownloadArchive := parallel_downloads.NewDownloadArchiveRecord(downloadId, "2023/12")
	thirdDownloadArchive.DownloadStatus = parallel_downloads.DownloadFailed
	thirdDownloadArchiveDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 6, 19, 45, 17, 321000000, time.UTC))
	thirdDownloadArchive.DownloadedAt = &thirdDownloadArchiveDownloadedAt
	err = persistDownloadArchiveRecord(thirdDownloadArchive)
	assert.NoError(t, err)

	fourthDownloadArchive := parallel_downloads.NewDownloadArchiveRecord(downloadId, "2023/13")
	err = persistDownloadArchiveRecord(fourthDownloadArchive)
	assert.NoError(t, err)

	event := events.APIGatewayV2HTTPRequest{
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "GET",
				Path:   "/api/faster/game",
			},
		},
		QueryStringParameters: map[string]string{
			"downloadId": downloadId.String(),
		},
	}
	actualResponse, err := statusChecker.Check(&event)
	assert.NoError(t, err)

	expectedResponseBody := fmt.Sprintf(
		`{
			"downloadId": "%v",
			"startAt": "2023-10-01T11:30:17Z",
			"lastDownloadedAt": "2023-10-06T19:45:17Z",
			"failed": 1,
			"succeed": 1,
			"done": 2,
			"pending": 2,
			"total": 4
		}`,
		downloadId,
	)
	assert.JSONEq(t, expectedResponseBody, actualResponse.Body, "Expected download status is not met!")
	assert.Equal(t, 200, actualResponse.StatusCode, "Expected status code is not met!")
}

func Test_download_request_not_found_is_responded_if_there_is_no_task_for_given_faster_download_id(t *testing.T) {

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	startedAtZulu := zulu.DateTimeFromTime(startAt)

	downloadId := parallel_downloads.NewDownloadId(userResource, startedAtZulu)

	event := events.APIGatewayV2HTTPRequest{
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "GET",
				Path:   "/api/faster/game",
			},
		},
		QueryStringParameters: map[string]string{
			"downloadId": downloadId.String(),
		},
	}

	actualResponse, err := api.WithRecover(statusChecker.Check)(&event)
	if err != nil {
		assert.FailNow(t, fmt.Sprintf("%v", err.Error()))
	}

	expectedResponseBody := fmt.Sprintf(`{"code":"DOWNLOAD_REQUEST_NOT_FOUND","message":"Download request %v not found"}`, downloadId)

	assert.JSONEq(t, expectedResponseBody, actualResponse.Body, "Expected error is not met!")
	assert.Equal(t, 422, actualResponse.StatusCode, "Expected status code is not met!")
}

func persistDownloadSummaryRecord(summary parallel_downloads.DownloadSummaryRecord) error {
	marshalledItems, err := dynamodbattribute.MarshalMap(summary)
	if err != nil {
		return err
	}

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(parallelDownloadsTable.Name),
		Item:      marshalledItems,
	})
	return err
}

func persistDownloadArchiveRecord(archive parallel_downloads.DownloadArchiveRecord) error {
	marshalledItems, err := dynamodbattribute.MarshalMap(archive)
	if err != nil {
		return err
	}

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(parallelDownloadsTable.Name),
		Item:      marshalledItems,
	})
	return err
}
