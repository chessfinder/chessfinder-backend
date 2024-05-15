package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/archives"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/games"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/wiremock/go-wiremock"
)

var awsConfig = aws.Config{
	Region:     aws.String("us-east-1"),
	Endpoint:   aws.String("http://localhost:4566"), // this is the LocalStack endpoint for all services
	DisableSSL: aws.Bool(true),
}

const chessDotComUrl = "http://0.0.0.0:18443"

var downloader = GameDownloader{
	notificationTopicArn:       "arn:aws:sns:us-east-1:000000000000:chessfinder_notification-Notifications.fifo",
	downloadsTableName:         "chessfinder_dynamodb-downloads",
	parallelDownloadsTableName: "chessfinder_dynamodb-parallelDownloads",
	archivesTableName:          "chessfinder_dynamodb-archivesV2",
	gamesTableName:             "chessfinder_dynamodb-gamesV2",
	metricsNamespace:           "chessfinder",
	downloadInfoExpiresIn:      24 * time.Hour,
	awsConfig:                  &awsConfig,
}
var awsSession = session.Must(session.NewSession(&awsConfig))
var dynamodbClient = dynamodb.New(awsSession)
var wiremockClient = wiremock.NewClient("http://0.0.0.0:18443")

var downloadsTable = downloads.DownloadsTable{
	Name:           downloader.downloadsTableName,
	DynamodbClient: dynamodbClient,
}

var gamesTable = games.GamesTable{
	Name:           downloader.gamesTableName,
	DynamodbClient: dynamodbClient,
}

var archivesTable = archives.ArchivesTable{
	Name:           downloader.archivesTableName,
	DynamodbClient: dynamodbClient,
}

var parallelDownloadsTable = parallel_downloads.DownloadsTable{
	Name:           downloader.parallelDownloadsTableName,
	DynamodbClient: dynamodbClient,
}

func (downloader GameDownloader) stubChessDotCom(username string, year string, month string) (rule *wiremock.StubRule, err error) {
	file, err := os.Open("testdata/2022-08_few_games.json")
	if err != nil {
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return
	}

	responseString := string(data)
	rule = wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%s/games/%s/%s", username, year, month))).
		WithHeader("Accept", wiremock.EqualTo("application/json")).
		WillReturnResponse(
			wiremock.NewResponse().
				WithStatus(http.StatusOK).
				WithHeader("Content-Type", "application/json").
				WithBody(responseString),
		)
	return
}
