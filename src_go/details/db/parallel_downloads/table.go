package parallel_downloads

import (
	"errors"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/batcher"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
)

type DownloadsTable struct {
	Name           string
	DynamodbClient *dynamodb.DynamoDB
}

var ErrInconsistantDownloadRecord = errors.New("inconsistant download record")

func (table DownloadsTable) InitiateDownloadRecord(userResource string, startAt time.Time, archives []string) (downloadId string, err error) {

	downloadRecord := NewDownloadSummaryRecord(userResource, len(archives), startAt)
	downloadSummaryRecordItems, err := dynamodbattribute.MarshalMap(downloadRecord)
	if err != nil {
		return
	}

	downloadSummaryRecordWriteRequest := &dynamodb.WriteRequest{
		PutRequest: &dynamodb.PutRequest{
			Item: downloadSummaryRecordItems,
		},
	}

	downloadArchives := make([]DownloadArchiveRecord, len(archives))
	for i, archiveMonth := range archives {
		downloadArchives[i] = NewDownloadArchiveRecord(downloadRecord.DownloadId, archiveMonth)
	}

	writeRequests := make([]*dynamodb.WriteRequest, len(downloadArchives)+1)
	writeRequests[0] = downloadSummaryRecordWriteRequest
	for i, downloadArchive := range downloadArchives {
		items, errOfMarshalling := dynamodbattribute.MarshalMap(downloadArchive)
		if errOfMarshalling != nil {
			err = errOfMarshalling
			return
		}
		writeRequest := &dynamodb.WriteRequest{
			PutRequest: &dynamodb.PutRequest{
				Item: items,
			},
		}
		writeRequests[i+1] = writeRequest
	}

	writeRequestsMatrix := batcher.Batcher(writeRequests, db.MaxBatchWriteLimit)

	for _, batch := range writeRequestsMatrix {

		unprocessedWriteRequests := map[string][]*dynamodb.WriteRequest{
			table.Name: batch,
		}

		for len(unprocessedWriteRequests) > 0 {
			var writeOutput *dynamodb.BatchWriteItemOutput
			writeOutput, err = table.DynamodbClient.BatchWriteItem(&dynamodb.BatchWriteItemInput{
				RequestItems: unprocessedWriteRequests,
			})

			if err != nil {
				return
			}

			unprocessedWriteRequests = writeOutput.UnprocessedItems
			time.Sleep(time.Millisecond * db.BatchWriteRateInMillis)
		}
	}

	downloadId = downloadRecord.DownloadId.String()

	return
}

func (table DownloadsTable) GetDownloadRecord(downloadId string) (downloadRecord *DownloadRecord, err error) {
	items, err := table.DynamodbClient.Query(&dynamodb.QueryInput{
		TableName:              aws.String(table.Name),
		KeyConditionExpression: aws.String("download_id = :download_id"),
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":download_id": {
				S: aws.String(downloadId),
			},
		},
	})

	if err != nil {
		return
	}

	if len(items.Items) == 0 {
		return
	}

	archives := []DownloadArchiveRecord{}
	summary := DownloadSummaryRecord{}
	for _, item := range items.Items {
		key := item["key"].S
		keyPrefix := strings.Split(*key, "#")[0]
		switch keyPrefix {
		case DownloadArchiveSortKeyPrefix:
			archive := DownloadArchiveRecord{}
			err = dynamodbattribute.UnmarshalMap(item, &archive)

			if err != nil {
				return
			}
			archives = append(archives, archive)
		case DownloadSummarySortKey:
			err = dynamodbattribute.UnmarshalMap(item, &summary)

			if err != nil {
				return
			}
		default:
		}
	}

	if len(archives) != summary.Total {
		err = ErrInconsistantDownloadRecord
		return
	}

	done := 0
	pending := 0
	succeed := 0
	failed := 0

	for _, archive := range archives {
		switch archive.DownloadStatus {
		case DownloadPending:
			pending++
		case DownloadSucceeded:
			done++
			succeed++
		case DownloadFailed:
			done++
			failed++
		}
	}

	lastDownloadedAt := summary.StartAt
	for _, archive := range archives {
		if archive.DownloadedAt != nil && archive.DownloadedAt.ToTime().After(lastDownloadedAt.ToTime()) {
			lastDownloadedAt = *archive.DownloadedAt
		}
	}

	downloadRecordCadidate := DownloadRecord{
		DownloadId:       summary.DownloadId,
		StartAt:          summary.StartAt,
		LastDownloadedAt: lastDownloadedAt,
		Pending:          pending,
		Done:             done,
		Succeed:          succeed,
		Failed:           failed,
		Total:            summary.Total,
	}

	downloadRecord = &downloadRecordCadidate
	return
}

func (table DownloadsTable) MarkAsSuccess(downloadId string, archiveMonth string, now zulu.DateTime) (err error) {
	_, err = table.DynamodbClient.UpdateItem(&dynamodb.UpdateItemInput{
		TableName: aws.String(table.Name),
		Key: map[string]*dynamodb.AttributeValue{
			"download_id": {
				S: aws.String(downloadId),
			},
			"key": {
				S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
			},
		},
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":download_status": {
				S: aws.String(string(DownloadSucceeded)),
			},
			":downloaded_at": {
				S: aws.String(now.String()),
			},
		},
		UpdateExpression: aws.String("SET download_status = :download_status, downloaded_at = :downloaded_at"),
	})
	return
}

func (table DownloadsTable) MarkAsFailure(downloadId string, archiveMonth string, now zulu.DateTime) (err error) {
	_, err = table.DynamodbClient.UpdateItem(&dynamodb.UpdateItemInput{
		TableName: aws.String(table.Name),
		Key: map[string]*dynamodb.AttributeValue{
			"download_id": {
				S: aws.String(downloadId),
			},
			"key": {
				S: aws.String(DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
			},
		},
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":download_status": {
				S: aws.String(string(DownloadFailed)),
			},
			":downloaded_at": {
				S: aws.String(now.String()),
			},
		},
		UpdateExpression: aws.String("SET download_status = :download_status, downloaded_at = :downloaded_at"),
	})
	return
}
