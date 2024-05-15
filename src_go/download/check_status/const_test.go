package main

import (
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
)

var awsConfig = aws.Config{
	Region:     aws.String("us-east-1"),
	Endpoint:   aws.String("http://localhost:4566"), // this is the LocalStack endpoint for all services
	DisableSSL: aws.Bool(true),
}

var statusChecker = DownloadStatusChecker{
	awsConfig:                  &awsConfig,
	downloadsTableName:         "chessfinder_dynamodb-downloads",
	parallelDownloadsTableName: "chessfinder_dynamodb-parallelDownloads",
}

var awsSession = session.Must(session.NewSession(&awsConfig))
var dynamodbClient = dynamodb.New(awsSession)
var downloadsTable = downloads.DownloadsTable{
	Name:           statusChecker.downloadsTableName,
	DynamodbClient: dynamodbClient,
}

var parallelDownloadsTable = parallel_downloads.DownloadsTable{
	Name:           "chessfinder_dynamodb-parallelDownloads",
	DynamodbClient: dynamodbClient,
}
