package games

import (
	"strconv"

	"github.com/aws/aws-sdk-go/service/dynamodb"
)

type GameRecord struct {
	UserResource string `dynamodbav:"user_resource"`
	GameId       GameId `dynamodbav:"game_id"`
	ArchiveMonth string `dynamodbav:"archive_month"`
	Resource     string `dynamodbav:"resource"`
	Pgn          string `dynamodbav:"pgn"`
	EndTimestamp int64  `dynamodbav:"end_timestamp"`
}

type GameId struct {
	value string
}

func NewGameRecord(userResource string, archiveMonth string, resource string, pgn string, endTimestamp int64) (game GameRecord) {
	gameId := NewGameId(archiveMonth, endTimestamp, resource)
	game = GameRecord{
		UserResource: userResource,
		GameId:       gameId,
		ArchiveMonth: archiveMonth,
		Resource:     resource,
		Pgn:          pgn,
		EndTimestamp: endTimestamp,
	}
	return
}

func NewGameId(archiveMonth string, endTimestamp int64, gameResource string) (gameId GameId) {
	gameId = GameId{value: archiveMonth + "#" + strconv.FormatInt(endTimestamp, 10) + "#" + gameResource}
	return
}

func (id GameId) String() string {
	return id.value
}

func (id GameId) MarshalDynamoDBAttributeValue(av *dynamodb.AttributeValue) error {
	av.S = &id.value
	return nil
}

func (e *GameId) UnmarshalDynamoDBAttributeValue(av *dynamodb.AttributeValue) error {
	if av.S == nil || *av.S == "" {
		return nil
	}

	e.value = *av.S
	return nil
}
