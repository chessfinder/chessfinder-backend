package main

import (
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/sqs"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/archives"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/wiremock/go-wiremock"
)

var awsConfig = aws.Config{
	Region:     aws.String("us-east-1"),
	Endpoint:   aws.String("http://localhost:4566"), // this is the LocalStack endpoint for all services
	DisableSSL: aws.Bool(true),
}

var notificationQueueUrl = "http://localhost:4566/000000000000/chessfinder_notification-Notifications.fifo"

const chessDotComUrl = "http://0.0.0.0:18443"

var downloader = ArchiveDownloader{
	downloadGamesQueueUrl:                    "http://localhost:4566/000000000000/chessfinder_sqs-DownloadGames.fifo",
	chessDotComUrl:                           chessDotComUrl,
	archivesTableName:                        "chessfinder_dynamodb-archivesV2",
	downloadsTableName:                       "chessfinder_dynamodb-downloads",
	parallelDownloadsTableName:               "chessfinder_dynamodb-parallelDownloads",
	parallelDownloadsByUserResourceIndexName: "chessfinder_dynamodb-parallelDownloadsByUserResource",
	notificationTopicArn:                     "arn:aws:sns:us-east-1:000000000000:chessfinder_notification-Notifications.fifo",
	metricsNamespace:                         "chessfinder",
	downloadInfoExpiresIn:                    24 * time.Hour,
	awsConfig:                                &awsConfig,
}

var awsSession = session.Must(session.NewSession(&awsConfig))

var dynamodbClient = dynamodb.New(awsSession)
var sqsClient = sqs.New(awsSession)

var wiremockClient = wiremock.NewClient("http://0.0.0.0:18443")

var downloadsTable = downloads.DownloadsTable{
	Name:           downloader.downloadsTableName,
	DynamodbClient: dynamodbClient,
}

var parallelDownloadsTable = parallel_downloads.DownloadsTable{
	Name:           downloader.parallelDownloadsTableName,
	DynamodbClient: dynamodbClient,
}

var parallelDownloadsByUserResourceIndex = parallel_downloads.DownloadsByUserResourceIndex{
	TableName:      downloader.parallelDownloadsTableName,
	IndexName:      downloader.parallelDownloadsByUserResourceIndexName,
	DynamodbClient: dynamodbClient,
}

var archivesTable = archives.ArchivesTable{
	Name:           downloader.archivesTableName,
	DynamodbClient: dynamodbClient,
}
