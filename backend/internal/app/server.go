package app

import (
	"context"
	"database/sql"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/unrealm-ai/kikoteam/backend/internal/config"
	managercontroller "github.com/unrealm-ai/kikoteam/backend/internal/manager/controller"
	assistantmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/assistant"
	demomcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/demo"
	grouphistory "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/grouphistory"
	humanconfirmation "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/humanconfirmation"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/inputattachments"
	platformmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/platform"
	delegation "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskdelegation"
	taskspacehistory "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/taskspacehistory"
	workitems "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/workitems"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/imagegen"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/channelprobe"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/dingtalksetup"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/feishugroups"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/feishusetup"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/wecomcontacts"
	mpcontroller "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/controller"
	mpintegration "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/integration"
	mprepo "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/repository"
	mpservice "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/repository"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/videogen"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/xiaohongshu"
	workspacemcp "github.com/unrealm-ai/kikoteam/backend/internal/webgw/mcp"
	"github.com/unrealm-ai/kikoteam/shared/localcodex"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func Run(stderr io.Writer, version string) (exitCode int) {
	log := slog.New(slog.NewJSONHandler(stderr, nil)).With("service", "backend", "version", version, "process_pid", os.Getpid())
	started := false
	defer func() {
		if started {
			log.Info("Backend exited", "event", "process.exited", "exit_code", exitCode)
		}
	}()
	cfg, err := config.Load()
	if err != nil {
		log.Error("Invalid configuration", "event", "startup.invalid_config", "error_code", "invalid_config", "reason", err.Error())
		return 1
	}
	origin := strings.TrimRight(cfg.Server.Origin, "/")
	u, e := url.Parse(origin)
	secret := cfg.AuthSecret
	dsn := cfg.DSN
	if e != nil || !validOrigin(u, cfg.AllowHTTPIPOrigin) || len(secret) < 32 || dsn == "" {
		log.Error("Set DATABASE_URL, KIKO_PUBLIC_ORIGIN and KIKO_AUTH_SECRET (32+ bytes)", "event", "startup.invalid_config", "error_code", "invalid_config")
		return 1
	}
	proxyOrigin, err := resolveModelProxyOrigin(origin, cfg.ModelProxyOrigin)
	if err != nil {
		log.Error(err.Error(), "event", "startup.invalid_config", "error_code", "invalid_config")
		return 1
	}
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		log.Error("Invalid PostgreSQL configuration", "event", "startup.invalid_database", "error_code", "invalid_config")
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Error("Database close failed", "event", "shutdown.database_failed", "error_code", "close_failed")
		}
	}()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	authStore := &repository.AuthStore{DB: db, InitCredits: mprepo.Signup, RewardReferral: mprepo.RewardReferral}
	mailSettings := &service.MailSettingsService{
		Store: &repository.MailSettingsStore{DB: db}, Secret: []byte(secret), AllowTest: authStore.Allow,
		SendTest: func(ctx context.Context, d service.MailSettingsDraft, to string) error {
			return integration.SMTPForSettings(d).SendTest(ctx, to)
		},
	}
	mailer := integration.RuntimeSMTP{Resolve: mailSettings.Runtime}
	var proxies []netip.Prefix
	if raw := cfg.Server.TrustedProxies; raw != "" {
		for _, cidr := range strings.Split(raw, ",") {
			p, err := netip.ParsePrefix(strings.TrimSpace(cidr))
			if err != nil {
				log.Error("Invalid trusted proxy CIDR", "event", "startup.invalid_config", "error_code", "invalid_proxy")
				return 1
			}
			proxies = append(proxies, p)
		}
	}
	proxySecrets := mpservice.Secrets{Root: []byte(secret)}
	proxyStore := mprepo.Store{DB: db}
	proxyUpstream := mpintegration.Upstream{HTTP: mpintegration.Client()}
	localCodex, err := configuredLocalCodexProbe()
	if err != nil {
		log.Warn("Local Codex disabled: invalid optional configuration", "event", "codex.local_unavailable", "error_code", "local_codex_config")
	}
	official := &mpservice.Models{Store: proxyStore, Secrets: proxySecrets, Upstream: proxyUpstream}
	auth := &service.AuthService{Store: authStore, Mailer: mailer, Secret: []byte(secret), ReadMailPolicy: mailSettings.Policy}
	ws := &service.WorkspaceService{Store: repository.NewWorkspaceStore(db), PublicURL: origin, ReadMailPolicy: mailSettings.Policy, MailSecret: []byte(secret)}
	models := &service.ModelService{OnReleaseError: func() {
		log.Warn("Model probe lease cleanup failed; will expire", "event", "model.probe_cleanup_failed", "error_code", "lease_cleanup_failed")
	}, Store: repository.NewModelStore(db), Prober: &integration.ModelProber{}, LocalCodex: localCodex, NormalizeEndpoint: integration.NormalizeModelEndpoint, Secret: []byte(secret)}

	assetConfig, err := skillasset.LoadConfig(os.Getenv)
	if err != nil {
		log.Error("Invalid asset storage configuration", "event", "startup.invalid_storage", "error_code", "invalid_config")
		return 1
	}
	assets, err := skillasset.NewStore(context.Background(), assetConfig)
	if err != nil {
		log.Error("Asset storage initialization failed", "event", "startup.storage_failed", "error_code", "storage_unavailable")
		return 1
	}
	defer func() {
		if closeErr := assets.Close(); closeErr != nil {
			log.Error("Asset storage close failed", "event", "shutdown.storage_failed", "error_code", "close_failed")
		}
	}()
	skills := &service.SkillService{Store: repository.NewSkillStore(db), Assets: assets}
	channelStore := repository.NewChannelStore(db)
	channels := &service.ChannelService{Store: channelStore, Secret: []byte(secret), CredentialProbe: &channelprobe.Client{}}
	wecomContacts := &service.WecomContactsService{Channels: channels, Store: &repository.WecomContactStore{DB: db}, Provider: &wecomcontacts.Client{}}
	feishuSetup := &service.FeishuSetupService{Store: &repository.FeishuSetupStore{DB: db}, Channels: channels, Provider: &feishusetup.Client{}}
	dingtalkSetup := &service.DingTalkSetupService{
		Store: &repository.DingTalkSetupStore{DB: db}, Channels: channels, Provider: &dingtalksetup.Client{},
	}
	hubToken, hubErr := loadHubToken()
	if hubErr != nil {
		log.Error("Invalid Hub token", "event", "startup.invalid_config")
		return 1
	}
	oauthApps := &service.OAuthAppService{Store: &repository.OAuthAppStore{DB: db}, Secret: []byte(secret),
		RedirectURI: origin + "/api/v1/auth/callbacks/plugin-oauth"}
	wechatDrafts := &repository.WechatDraftSettingsStore{DB: db}
	plugins := &service.PluginService{
		OAuthApps:   oauthApps,
		RedirectURI: origin + "/api/v1/auth/callbacks/plugin-oauth", Store: repository.NewPluginStore(db),
		Secret: []byte(secret), Probe: &integration.MCPProber{PrivateCIDRs: cfg.MCPPrivateCIDRs, WechatSettings: wechatDrafts.Current},
	}
	packages := &service.PackageService{Store: repository.NewPackageStore(db)}
	templates := &service.TemplateService{Store: &repository.TemplateStore{DB: db, EnsureKey: proxySecrets.EnsureKey}, Assets: assets}
	admins := &service.AdminService{Store: &repository.AdminStore{DB: db}}
	wecomGroupStore := &repository.WecomGroupRefreshStore{DB: db}
	videoWake := make(chan struct{}, 1)
	videos := &videogen.Service{Store: proxyStore, Secrets: proxySecrets, HTTP: integration.PublicHTTPClient(nil, 30*time.Second, 45*time.Second), Root: assetConfig.LocalRoot}
	images := &imagegen.Service{Logger: log, Store: proxyStore, Secrets: proxySecrets, HTTP: integration.PublicHTTPClient(nil, 5*time.Minute, 5*time.Minute), Root: assetConfig.LocalRoot}
	taskLinks := &service.TaskLinkSettingsService{Store: &repository.TaskLinkSettingsStore{DB: db}}
	landingPages := &service.LandingPageSettingsService{Store: &repository.LandingPageSettingsStore{DB: db}, PublicOrigin: origin}
	assistantStore := &repository.HostedAssistantStore{DB: db}
	var localFirstRun *service.LocalFirstRun
	if localFirstRunEnabled(origin, cfg.Server.TrustedProxies) {
		localFirstRun = &service.LocalFirstRun{Store: &repository.LocalFirstRunStore{Auth: authStore}, Verifier: localCodex}
	}
	agents := &service.AgentService{Store: &repository.AgentStore{DB: db, EnsureKey: proxySecrets.EnsureKey}}
	xhs, xhsAccounts, xhsRuntime, err := configureXiaohongshu(db, os.Getenv("KIKO_XHS_RUNTIME_URL"), os.Getenv("KIKO_XHS_RUNTIME_TOKEN"))
	if err != nil {
		log.Error("Invalid Xiaohongshu runtime configuration", "event", "startup.invalid_config")
		return 1
	}
	defer closeXiaohongshu(xhsRuntime)
	links := &service.WorkspaceMCP{Store: &repository.WorkspaceMCPStore{DB: db}, Secret: []byte(secret), Origin: origin}
	api := (&controller.Server{WorkspaceMCP: links, Xiaohongshu: xhs, Videos: videos, Images: images, DeveloperMode: &service.DeveloperModeService{Store: &repository.DeveloperModeStore{DB: db}}, Timezone: &service.TimezoneSettingsService{Store: &repository.TimezoneSettingsStore{DB: db}}, MarketOnboarding: &service.MarketOnboardingSettingsService{Store: &repository.MarketOnboardingSettingsStore{DB: db}}, Assistants: assistantStore, LocalFirstRun: localFirstRun, AssistantToolDescriptions: assistantToolDescriptions, WechatDrafts: wechatDrafts, TaskLinks: taskLinks, LandingPage: landingPages, Referrals: &repository.ReferralStore{DB: db}, Catalog: &repository.ResourceCatalog{DB: db, Assets: assets, Plugins: plugins}, SharingPolicies: &service.GroupSharingService{Store: &repository.GroupSharingStore{DB: db}}, PeopleSelectors: &service.PeopleSelectorService{Secret: []byte(secret), Channels: channels, Wecom: wecomContacts, Store: repository.NewPeopleSelectorStore(db, []byte(secret))}, GroupSelectors: &service.GroupSelectorService{Store: repository.NewGroupSelectorStore(db), Secret: []byte(secret)}, WecomGroups: &service.WecomGroupRefresh{Channels: channels, Store: wecomGroupStore}, ChannelGroups: &service.ChannelGroupDiscovery{Channels: channels, Store: &repository.ChannelGroupCache{DB: db}, Provider: &feishugroups.Client{}, Secret: []byte(secret)}, AgentUsage: &service.AgentUsageService{Store: &repository.AgentUsageStore{DB: db}}, WebGroups: &service.WebGroupService{Store: &repository.WebGroupStore{DB: db}}, WecomContacts: wecomContacts, Official: official, Templates: templates, Admin: admins, Channels: channels, FeishuSetup: feishuSetup, DingTalkSetup: dingtalkSetup, Skills: skills, Plugins: plugins, Packages: packages, Agents: agents, Models: models, Auth: auth, Workspaces: ws, Origin: origin, SecureCookies: u.Scheme == "https", Logger: log, TrustedProxies: proxies, MailSettings: mailSettings, OAuthApps: oauthApps, ChannelDownloads: &service.ChannelDownloadSettingsService{Store: &repository.ChannelDownloadSettingsStore{DB: db}}}).Handler()
	mux := http.NewServeMux()
	controller.ChannelInternalRoutes(mux, channels, hubToken)
	controller.WecomGroupRefreshInternalRoutes(mux, wecomGroupStore, hubToken)
	(mpcontroller.Proxy{WakeVideos: func() {
		select {
		case videoWake <- struct{}{}:
		default:
		}
	}, ReconcileImages: images.Reconcile, Calls: proxyStore, Secrets: proxySecrets, Upstream: proxyUpstream, Log: log}).Routes(mux, hubToken)
	managerStore := &managerrepo.Store{DB: db, WorkAssets: assets, ChannelLog: log, RuntimeRoot: assetConfig.LocalRoot, TriggerSecret: []byte(secret), ConsumeWecomControl: repository.ConsumeWecomControl([]byte(secret)), SnapshotCapabilities: repository.SnapshotCapabilities, EnsureAssistantModelKey: proxySecrets.EnsureKey}
	images.Sources = managerStore
	videos.Notify = managerStore.NotifyVideo
	managerService := &manager.Service{ProjectRoot: assetConfig.LocalRoot, Store: managerStore, CursorSecret: []byte(secret)}
	channelServer := &managercontroller.ChannelServer{Store: managerStore, Manager: managerService, Token: hubToken, Logger: log}
	channelServer.Routes(mux)
	channelServer.TriggerNotificationRoutes(mux)
	engineToken, err := loadRuntimeToken()
	if err != nil {
		log.Error("KIKO_ENGINE_TOKEN must have at least 32 bytes", "event", "startup.invalid_config")
		return 1
	}
	managementTools := platformmcp.Tools{Directory: &repository.EmployeeManagementStore{DB: db}, Agents: agents, Packages: packages}
	assistantmcp.MountPlatform(mux, managerStore, engineToken, managementTools.Server(true), managementTools.Server(false))

	assistantAllow := assistantStore.ToolAllowed
	assistantmcp.Mount(mux, managerStore, assistantAllow, engineToken, "demo", "task", demomcp.Server(engineToken))
	managerAPI := &managercontroller.Server{SearchAgents: agents, Videos: videos, Images: images, AssistantToolAllowed: assistantAllow, TrustedProxies: proxies, Runtime: &service.RuntimeService{Packages: packages, Skills: skills, Plugins: plugins}, Service: managerService, Engines: managerStore, EngineToken: engineToken, ResolveModelKey: func(ctx context.Context, w, actor string, c manager.Configuration) (string, error) {
		return models.RuntimeModelKey(ctx, w, actor, c.ModelProfileID, c.Protocol, c.BaseURL, c.ModelID)
	}, ResolveOfficialModel: func(ctx context.Context, w, actor, agent string, c *manager.Configuration) (string, error) {
		if err := models.AuthorizeOfficialRuntime(ctx, w, actor, agent); err != nil {
			return "", err
		}
		if c.Protocol == service.LocalCodexProtocol {
			return "", service.Fail("configuration_unusable", 422, "本地 Codex 仅支持在工作区配置")
		}
		c.BaseURL = proxyOrigin + "/model-proxy"
		if c.Protocol != "anthropic_messages" {
			c.BaseURL += "/v1"
		}
		c.ModelID = c.PlatformModelID
		return proxySecrets.RuntimeKey(ctx, db, w, agent, c.PlatformModelID, c.Protocol)
	}, Authenticate: func(ctx context.Context, token string) (string, error) {
		account, err := auth.Me(ctx, token)
		return account.ID, err
	}, Origin: origin, Logger: log}
	configureXiaohongshuManager(managerAPI, xhsAccounts, xhsRuntime)
	if xhs != nil {
		managerAPI.XiaohongshuWake = xhs.Wake
	}
	managerAPI.Routes(mux)
	err = registerManagerMCP(mux, managerStore, managerService, secret, engineToken, log)
	if err != nil {
		log.Error("Manager MCP contract invalid", "event", "startup.invalid_contract")
		return 1
	}
	mux.Handle("/api/", api)
	publicMCP, err := (workspacemcp.Gateway{Plugins: plugins, Links: links, Business: mux, Manager: managerService, Logger: log}).Handler()
	if err != nil {
		log.Error("Workspace MCP catalog invalid", "event", "startup.invalid_contract")
		return 1
	}
	mux.Handle("/mcp/workspace/{token}", publicMCP)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	static := cfg.Server.WebDir
	sessionActive := func(ctx context.Context, rawToken string) (bool, error) {
		if rawToken == "" {
			return false, nil
		}
		if _, err := auth.Me(ctx, rawToken); err != nil {
			var svcErr *service.Error
			if errors.As(err, &svcErr) && svcErr.Status == http.StatusUnauthorized {
				return false, nil
			}
			return false, err
		}
		return true, nil
	}
	mux.Handle("/", webFilesWithLanding(static, landingPages, sessionActive, log))
	addr := cfg.Server.Address
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := &http.Server{Addr: addr, Handler: noReferrer(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		log.Error("Invalid official template catalog", "reason", err.Error())
		return 1
	}
	defer startVideoWorker(ctx, videoWake, videos, log)()
	stopCatalog := startTemplateCatalog(ctx, db, catalog, assets, log)
	defer stopCatalog()
	defer startHostedAssistant(ctx, assistantStore, log)()
	channelCtx, cancelChannel := context.WithCancel(ctx)
	channelDone := make(chan struct{})
	go func() { defer close(channelDone); channelServer.Run(channelCtx) }()
	defer func() { cancelChannel(); <-channelDone }()
	notificationCtx, cancelNotification := context.WithCancel(ctx)
	notificationDone := make(chan struct{})
	go func() { defer close(notificationDone); channelServer.RunTriggerNotifications(notificationCtx) }()
	defer func() { cancelNotification(); <-notificationDone }()
	stopWebGroups := startWebGroupWorker(ctx, managerStore, log)
	defer stopWebGroups()
	stopHumanRejections := startHumanRejectionWorker(ctx, managerStore, log)
	defer stopHumanRejections()
	stopFeishuRegistration := startFeishuSetup(ctx, feishuSetup, log)
	defer stopFeishuRegistration()
	stopDingTalkRegistration := startDingTalkSetup(ctx, dingtalkSetup, log)
	defer stopDingTalkRegistration()
	stopDirectory := startChannelDirectory(ctx, channels, log)
	defer stopDirectory()
	stopChannelNotifications := startChannelNotifications(ctx, channelStore, hubToken, log)
	defer stopChannelNotifications()
	stopDispatch := startRuntimeDispatch(ctx, managerStore, log, engineToken, dsn, channelServer.WakeReplies)
	defer stopDispatch()
	defer startTriggerScheduleInitialization(ctx, managerStore, log, hubToken)()
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Error("HTTP listener failed", "event", "server.failed", "error_code", "listen_failed")
		return 1
	}
	stopAssetCleanup := startAssetCleanup(ctx, skills.Cleanup, log)
	defer stopAssetCleanup()
	deliveryCtx, cancelDelivery := context.WithCancel(ctx)
	deliveryDone := make(chan struct{})
	{
		dispatcher := &service.DeliveryDispatcher{Store: repository.NewDeliveryStore(db), Workspaces: ws, Sender: mailer, Secret: []byte(secret), ReadMailPolicy: mailSettings.Policy, OnError: func() {
			log.Error("Invitation dispatch attempt failed", "event", "invitation.delivery_failed", "error_code", "dispatch_failed")
		}}
		go func() {
			defer close(deliveryDone)
			if runErr := dispatcher.Run(deliveryCtx); runErr != nil && !errors.Is(runErr, context.Canceled) {
				log.Error("Invitation dispatcher stopped", "event", "invitation.dispatcher_stopped", "error_code", "dispatch_failed")
			}
		}()
	}
	defer func() {
		cancelDelivery()
		select {
		case <-deliveryDone:
		case <-time.After(15 * time.Second):
			log.Error("Invitation dispatcher shutdown timed out", "event", "shutdown.delivery_timeout", "error_code", "shutdown_timeout")
		}
	}()
	started = true
	exitCode = serveHTTP(ctx, server, listener, log)
	// NotifyContext was created from Background and has only signal causes here.
	if cause := context.Cause(ctx); cause != nil {
		log.Info("Backend stopping", "event", "shutdown.requested", "reason", cause.Error())
	}
	return exitCode
}

func serveHTTP(ctx context.Context, server *http.Server, listener net.Listener, log *slog.Logger) int {
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	log.Info("Backend listening", "event", "startup.ready", "address", server.Addr)
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP listener failed", "event", "server.failed", "error_code", "listen_failed")
			return 1
		}
	case <-ctx.Done():
		log.Info("Backend HTTP shutdown started", "event", "shutdown.started")
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Error("HTTP shutdown failed", "event", "shutdown.failed", "error_code", "shutdown_timeout")
			return 1
		}
	}
	return 0
}

func configureXiaohongshu(db *sql.DB, url, token string) (*service.XiaohongshuBindingService, *repository.XiaohongshuBindingStore, *xiaohongshu.RuntimeClient, error) {
	if url == "" && token == "" {
		return nil, nil, nil, nil
	}
	if len(token) < 32 {
		return nil, nil, nil, errors.New("xiaohongshu runtime token too short")
	}
	runtime, err := xiaohongshu.NewRuntimeClient(url, token)
	if err != nil {
		return nil, nil, nil, err
	}
	accounts := &repository.XiaohongshuBindingStore{DB: db}
	binding := &service.XiaohongshuBindingService{Store: accounts, Runtime: runtime}
	if wake := xiaohongshu.NewLocalRuntimeWake(os.Getenv("KIKO_XHS_RUNTIME_WAKE_DIR"), runtime); wake != nil {
		binding.Wake = wake
	}
	return binding, accounts, runtime, nil
}

func closeXiaohongshu(runtime *xiaohongshu.RuntimeClient) {
	if runtime != nil {
		runtime.CloseIdleConnections()
	}
}

func configureXiaohongshuManager(mgr *managercontroller.Server, accounts *repository.XiaohongshuBindingStore, runtime *xiaohongshu.RuntimeClient) {
	if accounts != nil {
		mgr.XiaohongshuAccounts = accounts
		mgr.XiaohongshuRuntime = runtime
	}
}

func validOrigin(u *url.URL, allowHTTPIP bool) bool {
	if !validHTTPOrigin(u) {
		return false
	}
	host := u.Hostname()
	return u.Scheme == "https" || host == "localhost" || host == "127.0.0.1" || (allowHTTPIP && net.ParseIP(host) != nil)
}

func validHTTPOrigin(u *url.URL) bool {
	return u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil
}

func resolveModelProxyOrigin(publicOrigin, configured string) (string, error) {
	if configured == "" {
		return publicOrigin, nil
	}
	origin := strings.TrimRight(configured, "/")
	u, err := url.Parse(origin)
	if err != nil || !validHTTPOrigin(u) {
		return "", errors.New("invalid KIKO_MODEL_PROXY_ORIGIN")
	}
	return origin, nil
}

func registerManagerMCP(mux *http.ServeMux, store *managerrepo.Store, mgr *manager.Service, secret, engineToken string, log *slog.Logger) error {
	handler, err := delegation.Handler(&manager.Delegation{Manager: mgr, Store: store, Secret: engineToken}, log)
	if err != nil {
		return err
	}
	mux.Handle("/mcp/task-delegation", handler)
	inputattachments.Register(mux, store, mgr, engineToken)
	history, err := grouphistory.Handler(&manager.GroupHistoryRuntime{Store: store, Secret: engineToken}, log)
	if err != nil {
		return err
	}
	mux.Handle("/mcp/group-history", history)
	if err := taskspacehistory.Register(mux, &manager.TaskSpaceHistory{Store: store, CursorSecret: []byte(secret)}, engineToken, log); err != nil {
		return err
	}
	if err := humanconfirmation.Register(mux, store, engineToken); err != nil {
		return err
	}
	if err := workitems.RegisterProgress(mux, store, engineToken); err != nil {
		return err
	}
	return workitems.RegisterWithLogger(mux, store, engineToken, log)
}

func noReferrer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func assistantToolDescriptions(key string) []service.AssistantToolDescription {
	switch key {
	case "demo":
		specs := demomcp.Definitions()
		out := make([]service.AssistantToolDescription, 0, len(specs))
		for _, spec := range specs {
			out = append(out, service.AssistantToolDescription{Name: spec.Name, Description: spec.Description})
		}
		return out
	default:
		return nil
	}
}

// Leave the interface nil when the optional deployment feature is unconfigured.
func configuredLocalCodexProbe() (service.LocalCodexVerifier, error) {
	if dir := os.Getenv(localcodex.DirectoryEnv); dir != "" {
		return integration.ManagedLocalCodexProbe{Directory: dir, ActivationDirectory: os.Getenv(localcodex.ActivationEnv)}, nil
	}
	probe, err := integration.NewLocalCodexProbe(os.Getenv(localcodex.AddressEnv), os.Getenv(localcodex.TokenEnv))
	if probe == nil {
		return nil, err
	}
	return probe, err
}
