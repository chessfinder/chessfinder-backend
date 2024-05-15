package main

import (
	"errors"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go/aws"
)

func main() {

	notificationTopicArn, notificationTopicArnExists := os.LookupEnv("NOTIFICATION_TOPIC_ARN")
	if !notificationTopicArnExists {
		panic(errors.New("NOTIFICATION_TOPIC_ARN is missing"))
	}

	downloadsTableName, downloadsTableNameExists := os.LookupEnv("DOWNLOADS_TABLE_NAME")
	if !downloadsTableNameExists {
		panic(errors.New("DOWNLOADS_TABLE_NAME is missing"))
	}

	parallelDownloadsTableName, parallelDownloadsTableNameExists := os.LookupEnv("PARALLEL_DOWNLOADS_TABLE_NAME")
	if !parallelDownloadsTableNameExists {
		panic(errors.New("PARALLEL_DOWNLOADS_TABLE_NAME is missing"))
	}

	archivesTableName, archivesTableNameExists := os.LookupEnv("ARCHIVES_TABLE_NAME")
	if !archivesTableNameExists {
		panic(errors.New("ARCHIVES_TABLE_NAME is missing"))
	}

	gamesTableName, gamesTableNameExists := os.LookupEnv("GAMES_TABLE_NAME")
	if !gamesTableNameExists {
		panic(errors.New("GAMES_TABLE_NAME is missing"))
	}

	downloadInfoExpiresInCadidate, downloadInfoExpiresInExists := os.LookupEnv("DOWNLOAD_INFO_EXPIRES_IN_SECONDS")
	if !downloadInfoExpiresInExists {
		panic(errors.New("DOWNLOAD_INFO_EXPIRES_IN_SECONDS is missing"))
	}

	downloadInfoExpiresIn, err := time.ParseDuration(downloadInfoExpiresInCadidate + "s")
	if err != nil {
		panic(err)
	}

	theStackName, theStackNameExists := os.LookupEnv("THE_STACK_NAME")
	if !theStackNameExists {
		panic(errors.New("THE_STACK_NAME is missing"))
	}

	awsRegion, awsRegionExists := os.LookupEnv("AWS_REGION")
	if !awsRegionExists {
		panic(errors.New("AWS_REGION is missing"))
	}

	downloader := GameDownloader{
		downloadsTableName:         downloadsTableName,
		parallelDownloadsTableName: parallelDownloadsTableName,
		archivesTableName:          archivesTableName,
		gamesTableName:             gamesTableName,
		notificationTopicArn:       notificationTopicArn,
		metricsNamespace:           theStackName,
		pgnFilter:                  PgnSqueezer{},
		downloadInfoExpiresIn:      downloadInfoExpiresIn,
		awsConfig: &aws.Config{
			Region: &awsRegion,
		},
	}

	lambda.Start(downloader.Download)

}
