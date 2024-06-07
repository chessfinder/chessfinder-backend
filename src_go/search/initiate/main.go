package main

import (
	"errors"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
)

func main() {

	archivesTableName, archivesTableNameExists := os.LookupEnv("ARCHIVES_TABLE_NAME")
	if !archivesTableNameExists {
		panic(errors.New("ARCHIVES_TABLE_NAME is missing"))
	}

	parallelDownloadsTableName, parallelDownloadsTableNameExists := os.LookupEnv("PARALLEL_DOWNLOADS_TABLE_NAME")
	if !parallelDownloadsTableNameExists {
		panic(errors.New("PARALLEL_DOWNLOADS_TABLE_NAME is missing"))
	}

	parallelDownloadsByUserResourceIndexName, parallelDownloadsByUserResourceIndexNameExists := os.LookupEnv("PARALLEL_DOWNLOADS_BY_USER_RESOURCE_INDEX_NAME")
	if !parallelDownloadsByUserResourceIndexNameExists {
		panic(errors.New("PARALLEL_DOWNLOADS_BY_USER_RESOURCE_INDEX_NAME is missing"))
	}

	searchesTableName, searchesTableNameExists := os.LookupEnv("SEARCHES_TABLE_NAME")
	if !searchesTableNameExists {
		panic(errors.New("SEARCHES_TABLE_NAME is missing"))
	}

	searchBoardQueueUrl, searchBoardQueueUrlExists := os.LookupEnv("SEARCH_BOARD_QUEUE_URL")
	if !searchBoardQueueUrlExists {
		panic(errors.New("SEARCH_BOARD_QUEUE_URL is missing"))
	}

	chessfinderValidationCoreFunctionName, chessfinderValidationCoreFunctionNameExists := os.LookupEnv("CHESSFINDER_VALIDATION_CORE_FUNCTION_NAME")
	if !chessfinderValidationCoreFunctionNameExists {
		panic(errors.New("CHESSFINDER_VALIDATION_CORE_FUNCTION_NAME is missing"))
	}

	searchInfoExpiresInCadidate, searchInfoExpiresInExists := os.LookupEnv("SEARCH_INFO_EXPIRES_IN_SECONDS")
	if !searchInfoExpiresInExists {
		panic(errors.New("SEARCH_INFO_EXPIRES_IN_SECONDS is missing"))
	}

	searchInfoExpiresIn, err := time.ParseDuration(searchInfoExpiresInCadidate + "s")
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

	awsConfig := &aws.Config{
		Region: &awsRegion,
	}

	registrar := SearchRegistrar{
		archivesTableName:                        archivesTableName,
		parallelDownloadsTableName:               parallelDownloadsTableName,
		parallelDownloadsByUserResourceIndexName: parallelDownloadsByUserResourceIndexName,
		searchesTableName:                        searchesTableName,
		searchBoardQueueUrl:                      searchBoardQueueUrl,
		searchInfoExpiresIn:                      searchInfoExpiresIn,
		metricsNamespace:                         theStackName,
		awsConfig:                                awsConfig,
		validator: DelegatedBoardValidator{
			FunctionName: chessfinderValidationCoreFunctionName,
			AwsConfig:    awsConfig,
		},
	}

	lambda.Start(api.WithRecover(registrar.RegisterSearchRequest))

}
