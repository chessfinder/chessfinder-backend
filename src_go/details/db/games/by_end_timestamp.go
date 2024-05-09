package games

import (
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
)

func (table GamesTable) QueryByEndTimestamp(userResource string, archiveResource string) (game *GameRecord, err error) {
	items, err := table.DynamodbClient.Query(&dynamodb.QueryInput{
		TableName:              aws.String(table.Name),
		KeyConditionExpression: aws.String("user_resource = :user_resource AND begins_with(game_id, :archive_resource)"),
		ExpressionAttributeValues: map[string]*dynamodb.AttributeValue{
			":user_resource": {
				S: aws.String(userResource),
			},
			":archive_resource": {
				S: aws.String(archiveResource),
			},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int64(1),
	})

	if err != nil {
		return
	}

	if len(items.Items) == 0 {
		return
	}

	gameCandidate := GameRecord{}
	err = dynamodbattribute.UnmarshalMap(items.Items[0], &gameCandidate)
	if err != nil {
		return
	}

	game = &gameCandidate
	return
}
