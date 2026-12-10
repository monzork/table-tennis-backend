package main

import (
	"context"
	"log/slog"
	"table-tennis-backend/internal/infrastructure/excel"
	webpushInfra "table-tennis-backend/internal/infrastructure/webpush"
	"table-tennis-backend/internal/interfaces/http/web"

	accountApp "table-tennis-backend/internal/application/account"
	"table-tennis-backend/internal/application/dashboard"
	"table-tennis-backend/internal/application/division"
	"table-tennis-backend/internal/application/event"
	"table-tennis-backend/internal/application/leaderboard"
	"table-tennis-backend/internal/application/match"
	"table-tennis-backend/internal/application/notification"
	"table-tennis-backend/internal/application/player"
	"table-tennis-backend/internal/application/tournament"
	adminDomain "table-tennis-backend/internal/domain/admin"
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/domain/tournaments"
	oauthinfra "table-tennis-backend/internal/infrastructure/oauth"
	pdfinfra "table-tennis-backend/internal/infrastructure/pdf"
	"table-tennis-backend/internal/infrastructure/persistence/bun"
	qrinfra "table-tennis-backend/internal/infrastructure/qrcode"
	"table-tennis-backend/internal/infrastructure/security"
	storageinfra "table-tennis-backend/internal/infrastructure/storage"
	svgchartinfra "table-tennis-backend/internal/infrastructure/svgchart"
	"table-tennis-backend/internal/interfaces/http/handler"
)

type Container struct {
	PlayerHandler       *handler.PlayerHandler
	EventHandler        *handler.EventHandler
	TournamentHandler   *handler.TournamentHandler
	MatchHandler        *handler.MatchHandler
	LeaderboardHandler  *handler.LeaderboardHandler
	DivisionHandler     *handler.DivisionHandler
	PublicHandler       *handler.PublicHandler
	QRHandler           *handler.QRHandler
	AuthHandler         *handler.AuthHandler
	AdminHandler        *handler.AdminHandler
	NotificationHandler *handler.NotificationHandler
	DashboardHandler    *handler.DashboardHandler
	AccountHandler      *handler.AccountHandler

	// StorageKeepAlive pings Supabase Storage on a randomised schedule; nil when it isn't configured.
	StorageKeepAlive *storageinfra.KeepAlive

	// Dispatcher runs async domain-event handlers; shutdown waits for it.
	Dispatcher *tournaments.InMemoryDispatcher
}

func NewContainer(store *web.SessionStore, cfg Config) *Container {
	var storageKeepAlive *storageinfra.KeepAlive
	playerRepo := bun.NewPlayerRepository(bun.DB)
	playerUC := player.NewRegisterPlayerUseCase(playerRepo)
	updatePlayerUC := player.NewUpdatePlayerUseCase(playerRepo)
	deletePlayerUC := player.NewDeletePlayerUseCase(playerRepo)
	importPlayerUC := player.NewImportPlayersUseCase(playerRepo, excel.Rows)
	getPlayerByIDUC := player.NewGetPlayerByIDUseCase(playerRepo)
	searchPlayerUC := player.NewSearchPlayersUseCase(playerRepo)
	searchPlayerSelectionUC := player.NewSearchPlayersForSelectionUseCase(playerRepo)
	eventRepo := bun.NewEventRepository(bun.DB)
	tournamentRepo := bun.NewTournamentRepository(bun.DB, eventRepo)

	dispatcher := tournaments.NewInMemoryDispatcher()
	enrollPlayerUC := event.NewEnrollPlayerUseCase(eventRepo, playerRepo, dispatcher)
	getTournamentsUC := event.NewGetEventsUseCase(eventRepo)

	leaderboardUC := leaderboard.NewGetLeaderboardUseCase(playerRepo)
	rankMovementUC := leaderboard.NewGetRankMovementUseCase(eventRepo)

	divisionRepo := bun.NewDivisionRepository(bun.DB)
	divisionUC := division.NewDivisionUseCase(divisionRepo)

	createTournamentUC := event.NewCreateEventUseCase(eventRepo, playerRepo)
	getTournamentByIDUC := event.NewGetEventByIDUseCase(eventRepo)
	updateTournamentUC := event.NewUpdateEventUseCase(eventRepo, playerRepo)
	deleteTournamentUC := event.NewDeleteEventUseCase(eventRepo)
	matchRepo := bun.NewMatchRepository(bun.DB, playerRepo)
	finishTournamentUC := event.NewFinishEventUseCase(eventRepo, matchRepo, playerRepo, divisionRepo).WithTransactions(bun.NewBunTransactionManager(bun.DB))
	recalculateTournamentEloUC := event.NewRecalculateEventEloUseCase(eventRepo, matchRepo, playerRepo, divisionRepo)
	exportTournamentUC := event.NewExportTournamentReportUseCase(eventRepo)
	pdfGenerator := pdfinfra.NewGoFpdfGenerator()
	exportTournamentPdfUC := event.NewExportTournamentPdfUseCase(eventRepo, divisionRepo, pdfGenerator)
	movePlayerUC := event.NewMovePlayerUseCase(eventRepo)
	createTeamUC := event.NewCreateTeamUseCase(eventRepo)
	deleteTeamUC := event.NewDeleteTeamUseCase(eventRepo)
	assignPlayerToTeamUC := event.NewAssignPlayerToTeamUseCase(eventRepo)
	removePlayerFromTeamUC := event.NewRemovePlayerFromTeamUseCase(eventRepo)
	regenerateSeedsUC := event.NewRegenerateGroupSeedsUseCase(eventRepo, matchRepo)
	dispatcher.Subscribe(tournaments.PlayerEnrolledEventName, func(ctx context.Context, e tournaments.Tournament) error {
		if pe, ok := e.(tournaments.PlayerEnrolledEvent); ok {
			_ = regenerateSeedsUC.Execute(ctx, pe.EventID)
		}
		return nil
	})
	updateParticipantEloUC := event.NewUpdateParticipantEloBeforeUseCase(eventRepo, regenerateSeedsUC)
	addGroupUC := event.NewAddGroupUseCase(eventRepo)
	chartGenerator := svgchartinfra.NewSVGGenerator()
	getPlayerStatsUC := player.NewGetPlayerTournamentStatsUseCase(playerRepo, eventRepo, tournamentRepo)
	getEloTrendUC := player.NewGetPlayerEloTrendUseCase(chartGenerator)
	playerHandler := handler.NewPlayerHandler(playerUC, updatePlayerUC, deletePlayerUC, getPlayerByIDUC, searchPlayerUC, searchPlayerSelectionUC, importPlayerUC, enrollPlayerUC, getTournamentsUC, getPlayerStatsUC, getEloTrendUC)
	playerHandler.WithExportPlayersUseCase(player.NewExportPlayersUseCase(playerRepo, excel.RosterExporter{}))
	idAccessLog := bun.NewIDAccessLogRepository(bun.DB)
	if cfg.SupabaseURL != "" && cfg.SupabaseKey != "" {
		supabaseStorage := storageinfra.NewSupabaseStorage(cfg.SupabaseURL, cfg.SupabaseKey, cfg.SupabaseBucket)
		playerHandler = playerHandler.WithUploader(supabaseStorage, pdfinfra.SanitizeIDPhoto).WithIDAccessLog(idAccessLog)
		updatePlayerUC.WithPhotoRemover(supabaseStorage)
		deletePlayerUC.WithPhotoRemover(supabaseStorage)
		storageKeepAlive = storageinfra.NewKeepAlive(supabaseStorage.Ping)
		pdfGenerator.WithPhotoDownloader(supabaseStorage)
	}

	tournamentHandler := handler.NewEventHandler(
		createTournamentUC,
		getTournamentByIDUC,
		updateTournamentUC,
		deleteTournamentUC,
		leaderboardUC,
		divisionUC,
		finishTournamentUC,
		exportTournamentUC,
		exportTournamentPdfUC,
		movePlayerUC,
		createTeamUC,
		deleteTeamUC,
		assignPlayerToTeamUC,
		removePlayerFromTeamUC,
		getTournamentsUC,
		event.NewGetOccupiedTablesUseCase(matchRepo),
		regenerateSeedsUC,
		updateParticipantEloUC,
		event.NewRemoveParticipantUseCase(eventRepo),
		event.NewSaveKnockoutSeedsUseCase(eventRepo, divisionRepo),
		event.NewToggleSeedingLockUseCase(eventRepo),
		addGroupUC,
		recalculateTournamentEloUC,
		event.NewStartKnockoutStageUseCase(eventRepo, matchRepo, divisionRepo),
		event.NewGetEventDetailViewUseCase(getTournamentByIDUC, leaderboardUC, divisionUC),
		event.NewGetPublicEventDetailViewUseCase(getTournamentByIDUC, leaderboardUC, divisionUC),
		event.NewGetPublicTVDashboardViewUseCase(getTournamentByIDUC, divisionUC),
		event.NewGetBoardViewUseCase(getTournamentByIDUC, divisionUC),
		event.NewGetEditFormViewUseCase(getTournamentByIDUC, leaderboardUC, divisionUC),
	)
	inactivitySettingsRepo := bun.NewInactivitySettingsRepository(bun.DB)
	tournamentHandler = tournamentHandler.WithInactivityDecay(tournament.NewApplyInactivityDecayUseCase(tournamentRepo, playerRepo, inactivitySettingsRepo).WithDivisionHolds(divisionRepo, playerRepo, divisionRepo))
	exportEventPdfUC := event.NewExportEventPdfUseCase(tournamentRepo, eventRepo, divisionRepo, pdfGenerator).WithIDAccessLog(idAccessLog)
	createEventUC := tournament.NewCreateTournamentUseCase(tournamentRepo, eventRepo, playerRepo, divisionRepo)
	getEventByIDUC := tournament.NewGetTournamentByIDUseCase(tournamentRepo)
	getAllEventsUC := tournament.NewGetAllTournamentsUseCase(tournamentRepo)
	deleteEventUC := tournament.NewDeleteTournamentUseCase(tournamentRepo)
	updateEventUC := tournament.NewUpdateTournamentUseCase(tournamentRepo)
	getBoardUC := tournament.NewGetBoardDataUseCase(tournamentRepo, divisionRepo)
	eventHandler := handler.NewTournamentHandler(createEventUC, updateEventUC, getEventByIDUC, getAllEventsUC, deleteEventUC, divisionUC, leaderboardUC, exportEventPdfUC, getBoardUC)
	eventHandler.WithEditEvents(tournament.NewEditTournamentEventsUseCase(tournamentRepo, eventRepo, matchRepo))
	eventHandler.WithAutoEnroll(event.NewAutoEnrollUseCase(tournamentRepo, playerRepo, event.NewEnrollPlayerUseCase(eventRepo, playerRepo, nil)).WithGroupDraw(regenerateSeedsUC))

	GetMatchesUC := match.NewGetMatchesUseCase(matchRepo)

	createMatchUC := match.NewCreateMatchUseCase(matchRepo, playerRepo, eventRepo, divisionRepo)
	updateScoreUC := match.NewUpdateMatchScoreUseCase(matchRepo, eventRepo)
	updateScoreUC.OnGroupResult = event.NewStartKnockoutStageUseCase(eventRepo, matchRepo, divisionRepo).Resync
	teamMatchUC := match.NewTeamMatchOrchestratorUseCase(matchRepo)
	startMatchUC := match.NewStartMatchUseCase(matchRepo, eventRepo, tournamentRepo, createMatchUC)

	notificationRepo := bun.NewPushSubscriptionRepository(bun.DB)
	broadcastNotificationUC := notification.NewBroadcastPushNotificationUseCase(notificationRepo, webpushInfra.NewSender(cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey))

	tournamentHandler = tournamentHandler.WithForfeitParticipant(event.NewForfeitParticipantUseCase(eventRepo, matchRepo, updateScoreUC))
	matchHandler := handler.NewMatchHandler(createMatchUC, updateScoreUC, playerRepo, matchRepo, eventRepo, tournamentRepo, finishTournamentUC, broadcastNotificationUC, teamMatchUC, startMatchUC, divisionRepo)

	distUC := leaderboard.NewGetDivisionDistributionUseCase(chartGenerator)
	leaderboardHandler := handler.NewLeaderboardHandler(leaderboardUC, divisionUC, distUC, rankMovementUC)
	divisionHandler := handler.NewDivisionHandler(divisionUC).WithHoldSettings(division.NewHoldSettingsUseCase(divisionRepo, playerRepo, bun.NewBunTransactionManager(bun.DB)))
	selfRegisterUC := event.NewSelfRegisterUseCase(eventRepo, playerRepo)
	publicHandler := handler.NewPublicHandler(playerUC, selfRegisterUC)

	qrGenerator := qrinfra.NewGoQRCodeGenerator()
	qrHandler := handler.NewQRHandler(qrGenerator)

	adminRepo := bun.NewAdminRepository(bun.DB)

	hasher := security.NewBcryptHasher()

	// Seed default admin if DB empty
	count, _ := adminRepo.Count(context.Background())
	if count == 0 && cfg.AdminPassword == "" {
		slog.Error("No admin exists and ADMIN_PASSWORD is not set: set it to create the first admin")
	} else if count == 0 {
		user := cfg.AdminUsername
		pass := cfg.AdminPassword
		hashed, err := hasher.Hash(pass)
		if err == nil {
			if a, err := adminDomain.NewAdmin(idgen.Generate(), user, hashed); err == nil {
				if err := adminRepo.Save(context.Background(), a); err != nil {
					slog.Error("Failed to seed the default admin", "err", err)
				}
			}
		}
	}

	authHandler := handler.NewAuthHandler(store, adminRepo, hasher)
	adminHandler := handler.NewAdminHandler(playerUC, createTournamentUC, createMatchUC, GetMatchesUC, leaderboardUC, getTournamentsUC, divisionUC, getAllEventsUC, bun.NewDashboardRepository(bun.DB))

	notificationHandler := handler.NewNotificationHandler(notificationRepo, cfg.VAPIDPublicKey, broadcastNotificationUC)

	dashboardRepo := bun.NewDashboardRepository(bun.DB)
	getDashboardViewUC := dashboard.NewGetPublicDashboardViewUseCase(dashboardRepo, chartGenerator)
	dashboardHandler := handler.NewDashboardHandler(getDashboardViewUC)

	// ── Guardian accounts (Google OAuth) + player self-service score
	// confirmation — entirely separate area from /admin, see
	// internal/interfaces/http/middleware/account_auth.go.
	accountRepo := bun.NewAccountRepository(bun.DB)
	googleClient := oauthinfra.NewGoogleClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL)

	loginWithGoogleUC := accountApp.NewLoginWithGoogleUseCase(accountRepo)
	getAccountByIDUC := accountApp.NewGetAccountByIDUseCase(accountRepo)
	updateAccountUC := accountApp.NewUpdateAccountUseCase(accountRepo)
	createChildPlayerUC := accountApp.NewCreateChildPlayerUseCase(playerRepo)
	getLinkedPlayersUC := accountApp.NewGetLinkedPlayersUseCase(playerRepo)
	getPlayerPendingMatchesUC := player.NewGetPlayerPendingMatchesUseCase(eventRepo, divisionRepo)
	getGuardianPendingMatchesUC := accountApp.NewGetGuardianPendingMatchesUseCase(getLinkedPlayersUC, getPlayerPendingMatchesUC)
	assignPlayerToAccountUC := accountApp.NewAssignPlayerToAccountUseCase(playerRepo, accountRepo)
	claimPlayerUC := accountApp.NewClaimPlayerUseCase(playerRepo)
	searchClaimableUC := accountApp.NewSearchClaimablePlayersUseCase(playerRepo)
	getPendingClaimsUC := accountApp.NewGetPendingPlayerClaimsUseCase(playerRepo, accountRepo)
	approveClaimUC := accountApp.NewApprovePlayerClaimUseCase(playerRepo)
	rejectClaimUC := accountApp.NewRejectPlayerClaimUseCase(playerRepo)

	proposeMatchScoreUC := match.NewProposeMatchScoreUseCase(matchRepo, eventRepo, playerRepo)
	confirmMatchScoreUC := match.NewConfirmMatchScoreUseCase(matchRepo, eventRepo, updateScoreUC)
	rejectMatchScoreProposalUC := match.NewRejectMatchScoreProposalUseCase(matchRepo)
	matchHandler.WithConfirmMatchScoreUseCase(confirmMatchScoreUC)

	accountHandler := handler.NewAccountHandler(
		store,
		googleClient,
		loginWithGoogleUC,
		getAccountByIDUC,
		updateAccountUC,
		createChildPlayerUC,
		getLinkedPlayersUC,
		getGuardianPendingMatchesUC,
		getPlayerByIDUC,
		updatePlayerUC,
		getPlayerPendingMatchesUC,
		proposeMatchScoreUC,
		confirmMatchScoreUC,
		rejectMatchScoreProposalUC,
	)
	playerHandler.WithAssignPlayerToAccountUseCase(assignPlayerToAccountUC)
	playerHandler.WithGetPlayerRankUseCase(player.NewGetPlayerRankUseCase(playerRepo))
	playerHandler.WithSetPlayerInactiveUseCase(player.NewSetPlayerInactiveUseCase(playerRepo))
	accountHandler.WithGetPlayerStatsUseCase(getPlayerStatsUC)
	accountHandler.WithClaimUseCases(claimPlayerUC, searchClaimableUC)
	adminHandler.WithClaimReviewUseCases(getPendingClaimsUC, approveClaimUC, rejectClaimUC)

	return &Container{
		Dispatcher:          dispatcher,
		StorageKeepAlive:    storageKeepAlive,
		PlayerHandler:       playerHandler,
		EventHandler:        tournamentHandler,
		TournamentHandler:   eventHandler,
		MatchHandler:        matchHandler,
		LeaderboardHandler:  leaderboardHandler,
		DivisionHandler:     divisionHandler,
		PublicHandler:       publicHandler,
		QRHandler:           qrHandler,
		AuthHandler:         authHandler,
		AdminHandler:        adminHandler,
		NotificationHandler: notificationHandler,
		DashboardHandler:    dashboardHandler,
		AccountHandler:      accountHandler,
	}
}
