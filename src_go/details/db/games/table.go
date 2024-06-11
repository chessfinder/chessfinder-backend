package games

import (
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/batcher"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
)

const BatchReadAmount = 100

type GamesTable struct {
	Name           string
	DynamodbClient *dynamodb.DynamoDB
}

func (table GamesTable) PutGameRecords(gameRecords []GameRecord) (err error) {

	gameRecordWriteRequests := make([]*dynamodb.WriteRequest, len(gameRecords))
	for i, gameRecord := range gameRecords {
		var missingGameRecordItems map[string]*dynamodb.AttributeValue
		missingGameRecordItems, err = dynamodbattribute.MarshalMap(gameRecord)
		if err != nil {
			return
		}
		writeRequest := &dynamodb.WriteRequest{
			PutRequest: &dynamodb.PutRequest{
				Item: missingGameRecordItems,
			},
		}
		gameRecordWriteRequests[i] = writeRequest
	}

	gameRecordWriteRequestsMatrix := batcher.Batcher(gameRecordWriteRequests, db.MaxBatchWriteLimit)

	for _, batch := range gameRecordWriteRequestsMatrix {

		unprocessedWriteRequests := map[string][]*dynamodb.WriteRequest{
			table.Name: batch,
		}
		round := 0

		for len(unprocessedWriteRequests) > 0 {
			var writeOutput *dynamodb.BatchWriteItemOutput
			writeOutput, err = table.DynamodbClient.BatchWriteItem(&dynamodb.BatchWriteItemInput{
				RequestItems: unprocessedWriteRequests,
			})

			if err != nil {
				fmt.Println("Batch write error", err)
				return
			}

			unprocessedWriteRequests = writeOutput.UnprocessedItems
			if round > 0 {
				if unprocessed, ok := unprocessedWriteRequests[table.Name]; ok {
					fmt.Println("Batch write round", round, "unprocessed items", len(unprocessed))
				}
			}
			round++
			time.Sleep(time.Millisecond * db.BatchWriteRateInMillis)
		}
	}

	return
}

func (table GamesTable) QueryGames(
	userResource string,
	lastKey map[string]*dynamodb.AttributeValue,
	limit int64,
) (
	games []GameRecord,
	nextKey map[string]*dynamodb.AttributeValue,
	err error,
) {

	var queryOutput *dynamodb.QueryOutput
	queryOutput, err = table.DynamodbClient.Query(&dynamodb.QueryInput{
		TableName:              &table.Name,
		KeyConditionExpression: aws.String("user_resource = :user_resource"),
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":user_resource": {
				S: aws.String(userResource),
			},
		},
		Limit:             aws.Int64(limit),
		ExclusiveStartKey: lastKey,
	})

	if err != nil {
		return
	}
	err = dynamodbattribute.UnmarshalListOfMaps(queryOutput.Items, &games)
	if err != nil {
		return
	}
	nextKey = queryOutput.LastEvaluatedKey
	return
}
