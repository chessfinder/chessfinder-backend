package parallel_downloads

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
)

const FasterDownloadIdPrefix = "FASTER"
const DownloadSummarySortKey = "summary"

type DownloadSummaryRecord struct {
	DownloadId   DownloadId    `dynamodbav:"download_id"`
	Key          string        `dynamodbav:"key"`
	UserResource string        `dynamodbav:"user_resource"`
	StartAt      zulu.DateTime `dynamodbav:"start_at"`
	Total        int           `dynamodbav:"total"`
}

func NewDownloadSummaryRecord(userResource string, total int, startAt time.Time) DownloadSummaryRecord {
	startedAt := zulu.DateTimeFromTime(startAt)
	consistentId := NewDownloadId(userResource, startedAt)
	return DownloadSummaryRecord{
		DownloadId:   consistentId,
		StartAt:      zulu.DateTimeFromTime(startAt),
		Key:          DownloadSummarySortKey,
		Total:        total,
		UserResource: userResource,
	}
}

type DownloadId struct {
	value string
}

func (id DownloadId) String() string { return id.value }

func NewDownloadId(userResource string, downloadStartedAt zulu.DateTime) DownloadId {
	rawDownloadId := userResource + "#" + downloadStartedAt.String()
	hash := sha256.Sum256([]byte(rawDownloadId))
	id := FasterDownloadIdPrefix + "#" + hex.EncodeToString(hash[:])
	return DownloadId{value: id}
}

func (id DownloadId) MarshalDynamoDBAttributeValue(av *dynamodb.AttributeValue) error {
	av.S = aws.String(id.String())
	return nil
}

func (e *DownloadId) UnmarshalDynamoDBAttributeValue(av *dynamodb.AttributeValue) error {
	if av.S == nil || *av.S == "" {
		return nil
	}
	e.value = *av.S
	return nil
}
