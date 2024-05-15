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

func Test_DownloadSummaryRecord_should_be_stored_in_correct_form(t *testing.T) {

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	total := 7

	download := NewDownloadSummaryRecord(
		userResource,
		total,
		startAt,
	)

	actualMarshalledItems, err := dynamodbattribute.MarshalMap(download)
	assert.NoError(t, err)

	expectedDownloadId := NewDownloadId(userResource, zulu.DateTimeFromTime(startAt))

	expectedMarshalledItems := map[string]*dynamodb.AttributeValue{
		"download_id": {
			S: aws.String(expectedDownloadId.String()),
		},
		"key": {
			S: aws.String(DownloadSummarySortKey),
		},
		"start_at": {
			S: aws.String("2023-10-01T11:30:17Z"),
		},
		"total": {
			N: aws.String("7"),
		},
		"user_resource": {
			S: aws.String(userResource),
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
					S: aws.String(expectedDownloadId.String()),
				},
				"key": {
					S: aws.String(DownloadSummarySortKey),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualDownload := DownloadSummaryRecord{}
	err = dynamodbattribute.UnmarshalMap(getArchiveOutput.Item, &actualDownload)
	assert.NoError(t, err)

	expectedDownload := download

	assert.Equal(t, expectedDownload.StartAt, actualDownload.StartAt)
	assert.Equal(t, expectedDownload.Total, actualDownload.Total)
}
