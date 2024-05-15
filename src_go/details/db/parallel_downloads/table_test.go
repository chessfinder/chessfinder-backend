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

func Test_DownloadTable_should_initiate_download_summary(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)

	archives := []string{"1", "2"}

	downloadId, err := downloadsTable.InitiateDownloadRecord(userResource, startAt, archives)
	assert.NoError(t, err)

	getDownloadSummaryOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId),
				},
				"key": {
					S: aws.String(DownloadSummarySortKey),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualDownloadSummary := DownloadSummaryRecord{}
	err = dynamodbattribute.UnmarshalMap(getDownloadSummaryOutput.Item, &actualDownloadSummary)
	assert.NoError(t, err)

	expectedDownloadSummary := NewDownloadSummaryRecord(
		userResource,
		2,
		startAt,
	)

	assert.Equal(t, expectedDownloadSummary, actualDownloadSummary)

	getFirstArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId),
				},
				"key": {
					S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archives[0]),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualFirstArchive := DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(getFirstArchiveOutput.Item, &actualFirstArchive)
	assert.NoError(t, err)

	expectedFirstArchive := NewDownloadArchiveRecord(expectedDownloadSummary.DownloadId, archives[0])
	assert.Equal(t, expectedFirstArchive, actualFirstArchive)

	getSecondArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId),
				},
				"key": {
					S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archives[1]),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualSecondArchive := DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(getSecondArchiveOutput.Item, &actualSecondArchive)
	assert.NoError(t, err)

	expectedSecondArchive := NewDownloadArchiveRecord(expectedDownloadSummary.DownloadId, archives[1])
	assert.Equal(t, expectedSecondArchive, actualSecondArchive)

}

func Test_DownloadTable_should_initiate_download_summary_for_a_lot_of_archives(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)

	numbersOfArchives := 1000
	archives := make([]string, numbersOfArchives)
	for i := 0; i < numbersOfArchives; i++ {
		archives[i] = uuid.New().String()
	}

	downloadId, err := downloadsTable.InitiateDownloadRecord(userResource, startAt, archives)
	assert.NoError(t, err)

	getDownloadOutput, err := dynamodbClient.Query(
		&dynamodb.QueryInput{
			TableName:              aws.String(downloadsTableName),
			KeyConditionExpression: aws.String("download_id = :download_id"),
			ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
				":download_id": {
					S: aws.String(downloadId),
				},
			},
		},
	)

	assert.NoError(t, err)
	assert.Len(t, getDownloadOutput.Items, numbersOfArchives+1)

}

func Test_DownloadTable_should_get_download_record_from_the_table(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 0, time.UTC)
	startAtZulu := zulu.DateTimeFromTime(startAt)
	downloadId := NewDownloadId(userResource, startAtZulu)

	summary := NewDownloadSummaryRecord(userResource, 7, startAt)
	err = persistDownloadSummaryRecord(summary)
	assert.NoError(t, err)

	firstDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/10")
	err = persistDownloadArchiveRecord(firstDownloadArchive)
	assert.NoError(t, err)

	secondDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/11")
	secondDownloadArchive.DownloadStatus = DownloadSucceeded
	secondDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 5, 19, 45, 17, 0, time.UTC))
	secondDownloadArchive.DownloadedAt = &secondDownloadedAt
	err = persistDownloadArchiveRecord(secondDownloadArchive)
	assert.NoError(t, err)

	thirdDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/12")
	thirdDownloadArchive.DownloadStatus = DownloadFailed
	thirdDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 6, 19, 45, 17, 0, time.UTC))
	thirdDownloadArchive.DownloadedAt = &thirdDownloadedAt
	err = persistDownloadArchiveRecord(thirdDownloadArchive)
	assert.NoError(t, err)

	fourthDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/01")
	err = persistDownloadArchiveRecord(fourthDownloadArchive)
	assert.NoError(t, err)

	fifthDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/02")
	fifthDownloadArchive.DownloadStatus = DownloadFailed
	fifthDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 7, 19, 45, 17, 0, time.UTC))
	fifthDownloadArchive.DownloadedAt = &fifthDownloadedAt
	err = persistDownloadArchiveRecord(fifthDownloadArchive)
	assert.NoError(t, err)

	sixthDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/03")
	err = persistDownloadArchiveRecord(sixthDownloadArchive)
	assert.NoError(t, err)

	seventhDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/04")
	err = persistDownloadArchiveRecord(seventhDownloadArchive)
	assert.NoError(t, err)

	downloadRecord, err := downloadsTable.GetDownloadRecord(downloadId.String())
	assert.NoError(t, err)
	assert.NotNil(t, downloadRecord)

	expectedDownloadRecord := DownloadRecord{
		DownloadId:       downloadId,
		StartAt:          startAtZulu,
		LastDownloadedAt: fifthDownloadedAt,
		Succeed:          1,
		Failed:           2,
		Done:             3,
		Pending:          4,
		Total:            7,
	}

	assert.Equal(t, expectedDownloadRecord, *downloadRecord)
}

func Test_DownloadTable_should_return_error_if_the_resource_is_inconsistant(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	startAtZulu := zulu.DateTimeFromTime(startAt)
	downloadId := NewDownloadId(userResource, startAtZulu)

	summary := NewDownloadSummaryRecord(userResource, 7, startAt)
	err = persistDownloadSummaryRecord(summary)
	assert.NoError(t, err)

	firstDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/10")
	err = persistDownloadArchiveRecord(firstDownloadArchive)
	assert.NoError(t, err)

	secondDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/11")
	secondDownloadArchive.DownloadStatus = DownloadSucceeded
	secondDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 5, 19, 45, 17, 321000000, time.UTC))
	secondDownloadArchive.DownloadedAt = &secondDownloadedAt
	err = persistDownloadArchiveRecord(secondDownloadArchive)
	assert.NoError(t, err)

	thirdDownloadArchive := NewDownloadArchiveRecord(downloadId, "2023/12")
	thirdDownloadArchive.DownloadStatus = DownloadFailed
	thirdDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 6, 19, 45, 17, 321000000, time.UTC))
	thirdDownloadArchive.DownloadedAt = &thirdDownloadedAt
	err = persistDownloadArchiveRecord(thirdDownloadArchive)
	assert.NoError(t, err)

	fourthDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/01")
	err = persistDownloadArchiveRecord(fourthDownloadArchive)
	assert.NoError(t, err)

	fifthDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/02")
	fifthDownloadArchive.DownloadStatus = DownloadFailed
	fifthDownloadedAt := zulu.DateTimeFromTime(time.Date(2023, time.October, 7, 19, 45, 17, 321000000, time.UTC))
	fifthDownloadArchive.DownloadedAt = &fifthDownloadedAt
	err = persistDownloadArchiveRecord(fifthDownloadArchive)
	assert.NoError(t, err)

	seventhDownloadArchive := NewDownloadArchiveRecord(downloadId, "2024/04")
	err = persistDownloadArchiveRecord(seventhDownloadArchive)
	assert.NoError(t, err)

	downloadRecord, err := downloadsTable.GetDownloadRecord(downloadId.String())
	assert.Nil(t, downloadRecord)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInconsistantDownloadRecord)

}

func Test_DownloadTable_should_return_nil_if_the_download_is_not_present_in_the_table(t *testing.T) {
	var err error

	downloadId := uuid.New().String()

	actualDownload, err := downloadsTable.GetDownloadRecord(downloadId)
	assert.NoError(t, err)
	assert.Nil(t, actualDownload)
}

func Test_DownloadTable_should_mark_the_download_process_as_success(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	startAtZulu := zulu.DateTimeFromTime(startAt)
	downloadId := NewDownloadId(userResource, startAtZulu)

	download := NewDownloadArchiveRecord(downloadId, "2023/10")
	err = persistDownloadArchiveRecord(download)
	assert.NoError(t, err)

	now := zulu.DateTimeFromTime(time.Date(2023, time.October, 5, 19, 45, 17, 321000000, time.UTC))

	err = downloadsTable.MarkAsSuccess(downloadId.String(), "2023/10", now)
	assert.NoError(t, err)

	actualDownload, err := fetchDownloadArchiveRecord(downloadId.String(), "2023/10")
	assert.NoError(t, err)
	assert.NotNil(t, actualDownload)

	expectedDownload := NewDownloadArchiveRecord(downloadId, "2023/10")
	expectedDownload.DownloadStatus = DownloadSucceeded
	expectedDownload.DownloadedAt = &now

	assert.Equal(t, expectedDownload, *actualDownload)
}

func Test_DownloadTable_should_mark_the_download_process_as_failure(t *testing.T) {
	var err error

	userResource := uuid.New().String()
	startAt := time.Date(2023, time.October, 1, 11, 30, 17, 123000000, time.UTC)
	startAtZulu := zulu.DateTimeFromTime(startAt)
	downloadId := NewDownloadId(userResource, startAtZulu)

	download := NewDownloadArchiveRecord(downloadId, "2023/10")
	err = persistDownloadArchiveRecord(download)
	assert.NoError(t, err)

	now := zulu.DateTimeFromTime(time.Date(2023, time.October, 5, 19, 45, 17, 321000000, time.UTC))

	err = downloadsTable.MarkAsFailure(downloadId.String(), "2023/10", now)
	assert.NoError(t, err)

	actualDownload, err := fetchDownloadArchiveRecord(downloadId.String(), "2023/10")
	assert.NoError(t, err)
	assert.NotNil(t, actualDownload)

	expectedDownload := NewDownloadArchiveRecord(downloadId, "2023/10")
	expectedDownload.DownloadStatus = DownloadFailed
	expectedDownload.DownloadedAt = &now

	assert.Equal(t, expectedDownload, *actualDownload)
}

func persistDownloadSummaryRecord(summary DownloadSummaryRecord) error {
	marshalledItems, err := dynamodbattribute.MarshalMap(summary)
	if err != nil {
		return err
	}

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(downloadsTableName),
		Item:      marshalledItems,
	})
	return err
}

func persistDownloadArchiveRecord(archive DownloadArchiveRecord) error {
	marshalledItems, err := dynamodbattribute.MarshalMap(archive)
	if err != nil {
		return err
	}

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(downloadsTableName),
		Item:      marshalledItems,
	})
	return err
}

func fetchDownloadArchiveRecord(downloadId string, archiveMonth string) (record *DownloadArchiveRecord, err error) {
	getArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(downloadsTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"download_id": {
					S: aws.String(downloadId),
				},
				"key": {
					S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
				},
			},
		},
	)

	if err != nil {
		return
	}

	if len(getArchiveOutput.Item) == 0 {
		return
	}

	recordCanididate := DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(getArchiveOutput.Item, &recordCanididate)
	if err != nil {
		return
	}

	record = &recordCanididate
	return
}
