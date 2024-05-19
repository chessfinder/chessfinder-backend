package main

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/games"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/searches"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/notification"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"go.uber.org/zap"
)

const MaxGamesToFind = 10

type BoardFinder struct {
	searchesTableName    string
	gamesTableName       string
	notificationTopicArn string
	searchInfoExpiresIn  time.Duration
	awsConfig            *aws.Config
	searcher             BoardSearcher
	maxGamesPerRequest   int
	maxGamesPerSearcher  int
	maxParallelSearchers int
}

func (finder *BoardFinder) Find(commands events.SQSEvent) (events.SQSEventResponse, error) {
	logger := logging.MustCreateZuluTimeLogger()
	defer logger.Sync()
	failedEvents := queue.ProcessMultiple(commands, finder, logger)
	return failedEvents, nil
}

func (finder *BoardFinder) ProcessSingle(
	message *events.SQSMessage,
	logger *zap.Logger,
) (commandProcessed *events.SQSBatchItemFailure, err error) {

	awsSession, err := session.NewSession(finder.awsConfig)
	if err != nil {
		logger.Error("impossible to create an AWS session!")
		return
	}
	dynamodbClient := dynamodb.New(awsSession)
	postman := notification.NewPostman(awsSession, finder.notificationTopicArn)

	defer func() {
		if err != nil {
			postman.SendNotification(message.MessageId, err.Error())
		}
	}()

	command := queue.SearchBoardCommand{}
	err = json.Unmarshal([]byte(message.Body), &command)
	if err != nil {
		logger.Error("impossible to unmarshal the command", zap.Error(err))
		return
	}

	logger = logger.With(zap.String("searchId", command.SearchId))
	logger = logger.With(zap.String("userId", command.UserResource))
	logger = logger.With(zap.String("board", command.Board))
	logger.Info("Processing command")

	logger.Info("getting the search record")
	searchesTable := searches.SearchesTable{
		Name:           finder.searchesTableName,
		DynamodbClient: dynamodbClient,
	}

	searchRecord, err := searchesTable.GetSearchRecord(command.SearchId)

	if err != nil {
		logger.Error("impossible to get the search record", zap.Error(err))
		return
	}

	if searchRecord == nil {
		logger.Error("search record not found")
		return
	}

	if searchRecord.Status != searches.InProgress {
		logger.Info("search already processed")
		return
	}

	logger = logger.With(zap.Int("total", searchRecord.Total))

	fetchGames := func(
		logger *zap.Logger,
		round int,
		lastKey map[string]*dynamodb.AttributeValue,
	) (
		nextKey map[string]*dynamodb.AttributeValue,
		gamePgns []GamePgn,
		err error,
	) {
		gamePgns = []GamePgn{}

		logger = logger.With(zap.Int("round", round))
		logger.Info("getting the game records")

		gameRecords, nextKey, err := games.GamesTable{
			Name:           finder.gamesTableName,
			DynamodbClient: dynamodbClient,
		}.QueryGames(command.UserResource, lastKey, int64(finder.maxGamesPerRequest))

		if err != nil {
			logger.Error("impossible to get the game records", zap.Error(err))
			return
		}

		if len(gameRecords) == 0 {
			logger.Info("no game records found")
			return
		}

		gamePgns = make([]GamePgn, len(gameRecords))
		for i, gameRecord := range gameRecords {
			gamePgns[i] = GamePgn{
				Resource: gameRecord.Resource,
				Pgn:      gameRecord.Pgn,
			}
		}
		return
	}

	type MatchingResult struct {
		examined      int
		matchedGames  []string
		errFromSearch error
	}

	analyseGames := func(
		logger *zap.Logger,
		gamePgns []GamePgn,
		resultChan chan<- MatchingResult,
	) {
		matchedGames, examined, errFromSearch := finder.searcher.Match(command.SearchId, command.Board, gamePgns, *logger)
		if errFromSearch != nil {
			logger.Error("impossible to match the board", zap.Error(err))
		}
		resultChan <- MatchingResult{
			examined:      examined,
			matchedGames:  matchedGames,
			errFromSearch: errFromSearch,
		}
	}

	effectiveParallelSearchers := searchRecord.Total/finder.maxGamesPerSearcher + 1
	effectiveParallelSearchers = min(effectiveParallelSearchers, finder.maxParallelSearchers)
	type expand struct{}
	matchingResultChan := make(chan MatchingResult)
	expansionTrggeringChan := make(chan expand, effectiveParallelSearchers)
	for i := 0; i < effectiveParallelSearchers; i++ {
		expansionTrggeringChan <- expand{}
	}

	totalMatchedGames := []string{}
	round := 0
	totalExamined := 0
	var lastKey map[string]*dynamodb.AttributeValue
	var errOfSearch error
	areGamesFinished := false

	shouldTerminate := func() bool {
		isSearchWeak := len(totalMatchedGames) >= MaxGamesToFind
		hasSearchFailed := errOfSearch != nil
		return isSearchWeak || areGamesFinished || hasSearchFailed
	}

	isTerminated := false
	waitingForTermination := sync.WaitGroup{}
	waitingForTermination.Add(1)

	watingForWorkersToFinish := sync.WaitGroup{}

	releasResources := func() {
		waitingForTermination.Wait()
		watingForWorkersToFinish.Wait()
		close(matchingResultChan)
		close(expansionTrggeringChan)
	}

	go releasResources()

	expansionTrggeringChanIsClosed := false
	matchingResultChanIsClosed := false
	for !expansionTrggeringChanIsClosed && !matchingResultChanIsClosed {
		select {
		case _, expansionTrggeringChanIsAlive := <-expansionTrggeringChan:
			if !expansionTrggeringChanIsAlive {
				expansionTrggeringChanIsClosed = true
				break
			}
			if shouldTerminate() {
				if !isTerminated {
					isTerminated = true
					waitingForTermination.Done()
				}
				break
			}

			round++
			var gamePgns []GamePgn
			lastKey, gamePgns, errOfSearch = fetchGames(logger, round, lastKey)
			areGamesFinished = len(lastKey) == 0
			go analyseGames(logger, gamePgns, matchingResultChan)
			watingForWorkersToFinish.Add(1)

		case result, matchingResultChanIsAlive := <-matchingResultChan:
			if !matchingResultChanIsAlive {
				matchingResultChanIsClosed = true
				break
			}
			if result.errFromSearch != nil {
				errOfSearch = result.errFromSearch
			}
			matchedGames := result.matchedGames
			totalMatchedGames = append(totalMatchedGames, matchedGames...)
			totalExamined += result.examined
			now := db.Zuludatetime(time.Now())
			errOfSearch = searchesTable.UpdateMatchings(command.SearchId, totalExamined, totalMatchedGames, now, finder.searchInfoExpiresIn)
			expansionTrggeringChan <- expand{}
			watingForWorkersToFinish.Done()
		}
	}

	logger.Info("search finished")

	searchStatus := searches.SearchedAll
	if len(totalMatchedGames) >= MaxGamesToFind || errOfSearch != nil {
		searchStatus = searches.SearchedPartially
	}

	logger.Info("updating the search record")

	err = searchesTable.UpdateStatus(command.SearchId, searchStatus)

	if err != nil {
		logger.Error("impossible to update the search record", zap.Error(err))
		return
	}

	logger.Info("search record updated")

	return
}
