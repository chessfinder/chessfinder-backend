package main

import (
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
)

func main() {

	downloadsTableName, downloadsTableNameExists := os.LookupEnv("DOWNLOADS_TABLE_NAME")
	if !downloadsTableNameExists {
		panic(errors.New("DOWNLOADS_TABLE_NAME is missing"))
	}

	fasterDownloadParallelUnitsCandidate, fasterDownloadParallelUnitsExists := os.LookupEnv("FASTER_DOWNLOAD_PARALLEL_UNITS")
	if !fasterDownloadParallelUnitsExists {
		panic(errors.New("FASTER_DOWNLOAD_PARALLEL_UNITS is missing"))
	}

	fasterDownloadParallelUnits := 0
	maybeFasterDownloadParallelUnits, err := strconv.Atoi(fasterDownloadParallelUnitsCandidate)
	if err == nil && maybeFasterDownloadParallelUnits > 0 {
		fasterDownloadParallelUnits = maybeFasterDownloadParallelUnits
	}

	parallelDownloadsTableName, parallelDownloadsTableNameExists := os.LookupEnv("PARALLEL_DOWNLOADS_TABLE_NAME")
	if !parallelDownloadsTableNameExists {
		panic(errors.New("PARALLEL_DOWNLOADS_TABLE_NAME is missing"))
	}

	parallelDownloadsByUserResourceIndexName, parallelDownloadsByUserResourceIndexNameExists := os.LookupEnv("PARALLEL_DOWNLOADS_BY_USER_RESOURCE_INDEX_NAME")
	if !parallelDownloadsByUserResourceIndexNameExists {
		panic(errors.New("PARALLEL_DOWNLOADS_BY_USER_RESOURCE_INDEX_NAME is missing"))
	}

	archivesTableName, archivesTableNameExists := os.LookupEnv("ARCHIVES_TABLE_NAME")
	if !archivesTableNameExists {
		panic(errors.New("ARCHIVES_TABLE_NAME is missing"))
	}

	chessDotComUrl, chessDotComUrlExists := os.LookupEnv("CHESS_DOT_COM_URL")
	if !chessDotComUrlExists {
		panic(errors.New("CHESS_DOT_COM_URL is missing"))
	}

	downloadGamesQueueUrl, downloadGamesQueueUrlExists := os.LookupEnv("DOWNLOAD_GAMES_QUEUE_URL")
	if !downloadGamesQueueUrlExists {
		panic(errors.New("DOWNLOAD_GAMES_QUEUE_URL is missing"))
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

	notificationTopicArn, notificationTopicArnExists := os.LookupEnv("NOTIFICATION_TOPIC_ARN")
	if !notificationTopicArnExists {
		panic(errors.New("NOTIFICATION_TOPIC_ARN is missing"))
	}

	awsRegion, awsRegionExists := os.LookupEnv("AWS_REGION")
	if !awsRegionExists {
		panic(errors.New("AWS_REGION is missing"))
	}

	checker := ArchiveDownloader{
		fasterDownloadParallelUnits:              fasterDownloadParallelUnits,
		downloadsTableName:                       downloadsTableName,
		parallelDownloadsTableName:               parallelDownloadsTableName,
		parallelDownloadsByUserResourceIndexName: parallelDownloadsByUserResourceIndexName,
		archivesTableName:                        archivesTableName,
		downloadGamesQueueUrl:                    downloadGamesQueueUrl,
		chessDotComUrl:                           chessDotComUrl,
		metricsNamespace:                         theStackName,
		downloadInfoExpiresIn:                    downloadInfoExpiresIn,
		notificationTopicArn:                     notificationTopicArn,
		awsConfig: &aws.Config{
			Region: &awsRegion,
		},
	}

	lambda.Start(api.WithRecover(checker.DownloadArchiveAndDistributeDownloadGameCommands))
}
