package parallel_downloads

import (
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
)

type DownloadsByUserResourceIndex struct {
	TableName      string
	IndexName      string
	DynamodbClient *dynamodb.DynamoDB
}

func (table DownloadsByUserResourceIndex) LatestDownloadSummary(userResource string) (downloadSummary *DownloadSummaryRecord, err error) {
	items, err := table.DynamodbClient.Query(&dynamodb.QueryInput{
		TableName:              aws.String(table.TableName),
		IndexName:              aws.String(table.IndexName),
		KeyConditionExpression: aws.String("user_resource = :user_resource"),
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":user_resource": {
				S: aws.String(userResource),
			},
		},
		Limit:            aws.Int64(1),
		ScanIndexForward: aws.Bool(false),
	})

	if err != nil {
		return
	}

	if len(items.Items) == 0 {
		return
	}

	downloadSummaryCandidate := DownloadSummaryRecord{}
	err = dynamodbattribute.UnmarshalMap(items.Items[0], &downloadSummaryCandidate)
	if err != nil {
		return
	}

	downloadSummary = &downloadSummaryCandidate
	return
}
