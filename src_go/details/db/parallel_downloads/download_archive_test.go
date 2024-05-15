package parallel_downloads

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func Test_NewDownloadArchiveRecord_should_be_stored_in_correct_form(t *testing.T) {

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	downloadId := NewDownloadId(userResource, zulu.DateTimeFromTime(startAt))
	archiveMonth := "2023/10"

	download := NewDownloadArchiveRecord(downloadId, archiveMonth)

	actualMarshalledItems, err := dynamodbattribute.MarshalMap(download)
	assert.NoError(t, err)

	expectedMarshalledItems := map[string]*dynamodb.AttributeValue{
		"download_id": {
			S: aws.String(downloadId.String()),
		},
		"key": {
			S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
		},
		"download_status": {
			S: aws.String(string(DownloadPending)),
		},
	}

	assert.Equal(t, expectedMarshalledItems, actualMarshalledItems)

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(downloadsTableName),
		Item:      actualMarshalledItems,
	})

	assert.NoError(t, err)

	getArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId.String()),
				},
				"key": {
					S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualDownload := DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(getArchiveOutput.Item, &actualDownload)
	assert.NoError(t, err)

	expectedDownload := download

	assert.Equal(t, actualDownload, expectedDownload)
}

func Test_FinishedDownloadArchiveRecord_should_be_stored_in_correct_form(t *testing.T) {

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	downloadId := NewDownloadId(userResource, zulu.DateTimeFromTime(startAt))
	archiveMonth := "2023/10"

	download := NewDownloadArchiveRecord(downloadId, archiveMonth)
	downloadedAt := time.Date(2023, time.October, 5, 19, 45, 17, 321000000, time.UTC)
	download.DownloadStatus = DownloadSucceeded
	downloadedAtZulu := zulu.DateTimeFromTime(downloadedAt)
	download.DownloadedAt = &downloadedAtZulu

	actualMarshalledItems, err := dynamodbattribute.MarshalMap(download)
	assert.NoError(t, err)

	expectedMarshalledItems := map[string]*dynamodb.AttributeValue{
		"download_id": {
			S: aws.String(downloadId.String()),
		},
		"key": {
			S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
		},
		"download_status": {
			S: aws.String(string(DownloadSucceeded)),
		},
		"downloaded_at": {
			S: aws.String("2023-10-05T19:45:17Z"),
		},
	}

	assert.Equal(t, expectedMarshalledItems, actualMarshalledItems)

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(downloadsTableName),
		Item:      actualMarshalledItems,
	})

	assert.NoError(t, err)

	getArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId.String()),
				},
				"key": {
					S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualDownload := DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(getArchiveOutput.Item, &actualDownload)
	assert.NoError(t, err)

	expectedDownload := download

	assert.Equal(t, actualDownload, expectedDownload)
}
