package games

import (
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func Test_GameRecord_should_be_stored_in_correct_form(t *testing.T) {

	userResource := uuid.New().String()
	archiveMonth := uuid.New().String()
	endTimestamp := int64(1696706773)
	resource := uuid.New().String()
	pgn := uuid.New().String()

	game := NewGameRecord(
		userResource,
		archiveMonth,
		resource,
		pgn,
		endTimestamp,
	)

	actualMarshalledItems, err := dynamodbattribute.MarshalMap(game)
	assert.NoError(t, err)

	expectedMarshalledItems := map[string]*dynamodb.AttributeValue{
		"user_resource": {
			S: aws.String(userResource),
		},
		"archive_month": {
			S: aws.String(archiveMonth),
		},
		"game_id": {
			S: aws.String(archiveMonth + "#" + strconv.FormatInt(endTimestamp, 10) + "#" + resource),
		},
		"resource": {
			S: aws.String(resource),
		},
		"pgn": {
			S: aws.String(pgn),
		},
		"end_timestamp": {
			N: aws.String("1696706773"),
		},
	}

	assert.Equal(t, expectedMarshalledItems, actualMarshalledItems)

	_, err = dynamodbClient.PutItem(&dynamodb.PutItemInput{
		TableName: aws.String(gamesTableName),
		Item:      actualMarshalledItems,
	})
	assert.NoError(t, err)

	getArchiveOutput, err := dynamodbClient.GetItem(
		&dynamodb.GetItemInput{
			TableName: aws.String(gamesTableName),
			Key: map[string]*dynamodb.AttributeValue{
				"user_resource": {
					S: aws.String(userResource),
				},
				"game_id": {
					S: aws.String(archiveMonth + "#" + strconv.FormatInt(endTimestamp, 10) + "#" + resource),
				},
			},
		},
	)

	assert.NoError(t, err)

	actualGame := GameRecord{}
	err = dynamodbattribute.UnmarshalMap(getArchiveOutput.Item, &actualGame)
	assert.NoError(t, err)

	expectedGame := game

	assert.Equal(t, expectedGame, actualGame)
}
