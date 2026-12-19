package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	iofs "io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/WikitTeam/ProjectWikit/internal/account"
	"github.com/WikitTeam/ProjectWikit/internal/admin"
	"github.com/WikitTeam/ProjectWikit/internal/articlepage"
	"github.com/WikitTeam/ProjectWikit/internal/backup"
	"github.com/WikitTeam/ProjectWikit/internal/compress"
	"github.com/WikitTeam/ProjectWikit/internal/config"
	"github.com/WikitTeam/ProjectWikit/internal/db"
	"github.com/WikitTeam/ProjectWikit/internal/entry"
	"github.com/WikitTeam/ProjectWikit/internal/i18n"
	"github.com/WikitTeam/ProjectWikit/internal/localitem"
	"github.com/WikitTeam/ProjectWikit/internal/media"
	"github.com/WikitTeam/ProjectWikit/internal/mediaurl"
	"github.com/WikitTeam/ProjectWikit/internal/migrate"
	"github.com/WikitTeam/ProjectWikit/internal/module"
	"github.com/WikitTeam/ProjectWikit/internal/mount"
	"github.com/WikitTeam/ProjectWikit/internal/pagerender"
	"github.com/WikitTeam/ProjectWikit/internal/paths"
	"github.com/WikitTeam/ProjectWikit/internal/pgbundle"
	"github.com/WikitTeam/ProjectWikit/internal/proxyheader"
	"github.com/WikitTeam/ProjectWikit/internal/respheader"
	"github.com/WikitTeam/ProjectWikit/internal/routing"
	"github.com/WikitTeam/ProjectWikit/internal/secretfile"
	"github.com/WikitTeam/ProjectWikit/internal/seed"
	"github.com/WikitTeam/ProjectWikit/internal/site"
	"github.com/WikitTeam/ProjectWikit/internal/sitemap"
	"github.com/WikitTeam/ProjectWikit/internal/static"
	"github.com/WikitTeam/ProjectWikit/internal/update"
	"github.com/WikitTeam/ProjectWikit/internal/userpage"
	"github.com/WikitTeam/ProjectWikit/internal/version"
	"github.com/WikitTeam/ProjectWikit/internal/webapi"
	staticfiles "github.com/WikitTeam/ProjectWikit/static"
)

const (
	envDatabase     = "DATABASE_URL"
	envSecretKey    = "SECRET_KEY"
	envGoogleTag    = "GOOGLE_TAG_ID"
	envUploadLimit  = "MEDIA_UPLOAD_LIMIT"
	envMailHost     = "EMAIL_HOST"
	envMailPort     = "EMAIL_PORT"
	envMailUser     = "EMAIL_USERNAME"
	envMailPassword = "EMAIL_PASSWORD"
	envMailTLS      = "EMAIL_USE_TLS"
	envMailImplicit = "EMAIL_IMPLICIT_TLS"
	envMailEngine   = "EMAIL_ENGINE"
	envMailFrom     = "EMAIL_DEFAULT_FROM"

	envWikidotUser      = "PWIKIT_WIKIDOT_USERNAME"
	envWikidotPassword  = "PWIKIT_WIKIDOT_PASSWORD"
	wikidotPasswordFile = "wikidot-password"

	envStorageLimit = "ABSOLUTE_MEDIA_UPLOAD_LIMIT"
	envTLS          = "PWIKIT_TLS"
	envTLSCert      = "PWIKIT_TLS_CERT"
	envTLSKey       = "PWIKIT_TLS_KEY"
	envTLSListen    = "PWIKIT_TLS_LISTEN"
	envACMEEmail    = "PWIKIT_ACME_EMAIL"
	envACMEDir      = "PWIKIT_ACME_DIRECTORY"
	envUpdateAuto   = "PWIKIT_UPDATE_AUTO"
	envUpdateBanner = "PWIKIT_UPDATE_PUBLIC_BANNER"
	envUpdateCheck  = "PWIKIT_UPDATE_CHECK"
	envUpdateWindow = "PWIKIT_UPDATE_WINDOW"
	envUpdateZone   = "PWIKIT_UPDATE_TIME_ZONE"
	envUpdateMinAge = "PWIKIT_UPDATE_MIN_AGE"
	envUpdateMirror = "PWIKIT_UPDATE_MIRROR"
	defaultListen   = "127.0.0.1:8080"
	defaultTLSPlain = ":80"
	defaultTLSAddr  = ":443"
	sessionKeyFile  = "session-key"
)

func main() {
	if handled, err := runAsService(os.Args[1:]); handled || err != nil {
		if err != nil {
			fmt.Fprintln(os.Stderr, "pwikit: "+err.Error())
			os.Exit(1)
		}
		return
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pwikit: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("missing subcommand")
	}
	if instanceCommands[args[0]] {
		if p, err := paths.New(dataDirArg(args[1:])); err == nil {
			if _, err := os.Stat(p.Config()); err == nil {
				handState(p)
			}
			if handled, err := asOwner(p.Root()); handled || err != nil {
				return err
			}
		}
	}
	switch args[0] {
	case "serve":
		return serve(context.Background(), args[1:])
	case "modules":
		return printModules()
	case "render":
		return render(args[1:])
	case "migrate":
		return migrateCommand(args[1:])
	case "createsite":
		return createSite(args[1:])
	case "site":
		return siteCommand(args[1:])
	case "storage":
		return storageCommand(args[1:])
	case "admin":
		return adminCommand(args[1:])
	case "user":
		return userCommand(args[1:])
	case "backup":
		return backupCommand(args[1:])
	case "seed":
		return seedPages(args[1:])
	case "import":
		return importCommand(args[1:])
	case "reindex":
		return reindex(args[1:])
	case "mirror":
		return mirrorCommand(args[1:])
	case "unpack-postgres":
		return unpackPostgres(args[1:])
	case "service":
		return serviceCommand(args[1:])
	case "path":
		return pathCommand(args[1:])
	case "update":
		return updateCommand(args[1:])
	case "version", "-version", "--version":
		return printVersion()
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: pwikit <command> [options]

Commands:
  serve       start the HTTP server
  createsite  create the site this database serves
  site        list, rebind or delete the sites, or set their upload limits
  storage     copy the uploaded files between the files folder and a bucket
  admin       create an administrator or give an account every right
  user        merge two accounts, or delete imported accounts no site uses
  backup      write, check, list or put back a backup
  seed        write the pages a new site starts with
  import      import an unpacked wikidot backup
  reindex     put every page of a site back into the search index and record its links
  mirror      keep copies of pages included from other Wikidot wikis
  service     start pwikit whenever the machine boots
  path        make pwikit runnable by name from any directory
  update      install a newer release, or put back the one before it
  render      render wikitext read from stdin or a file
  migrate     apply or inspect the schema migrations
  modules     print the wikidot module list
  version     show which release this is
  help        show this help
`)
}

func serve(ctx context.Context, args []string) (err error) {
	o := newServeOptions()
	if err := o.fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	p, err := paths.New(*o.dataDir)
	if err != nil {
		return err
	}
	if err := update.CheckInstance(p.Root()); err != nil {
		return err
	}
	if err := configLinkTrusted(p.Config()); err != nil {
		return err
	}
	if err := prepareDataDir(p); err != nil {
		return err
	}
	cfg, err := config.Load(p.Config())
	if err != nil {
		return err
	}
	mode, err := o.resolve(cfg)
	if err != nil {
		return err
	}
	updates, err := o.updateSettings(cfg)
	if err != nil {
		return err
	}
	if *o.secret == "" {
		if *o.secret, err = secretfile.Ensure(p.Secrets(), sessionKeyFile); err != nil {
			return err
		}
	}

	log, closeLog, err := openLog(*o.logFile)
	if err != nil {
		return err
	}
	defer closeLog()
	if cfg.Mail.Password != "" && config.ReadableByOthers(p.Config()) {
		log.Warn("pwikit.toml holds the mail password and other accounts on this machine can read it", "path", p.Config())
	}
	if cfg.Wikidot.Password != "" && config.ReadableByOthers(p.Config()) {
		log.Warn("pwikit.toml holds the Wikidot password and other accounts on this machine can read it", "path", p.Config())
	}
	exposed := ""
	if exe, err := runningExecutable(); err == nil {
		exposed = protectInstance(p, update.RecordedExecutable(exe))
	}
	if exposed != "" {
		log.Warn("pwikit runs as root from a place another account can change", "detail", exposed)
	}

	// Caught this early so a stop during a slow PostgreSQL start still stops PostgreSQL.
	ctx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	dsn, err := withPasswordFile(*o.database)
	if err != nil {
		return err
	}
	bundledPostgres := ""
	if dsn == "" {
		if update.NoExec(p.Root()) {
			return fmt.Errorf("%s is on a filesystem mounted noexec, so the bundled PostgreSQL cannot run from it. "+
				"Mount it without noexec, move the pwikit directory, or use a PostgreSQL of your own with -database", p.Root())
		}
		bundledPostgres = pgbundle.Version
		bundled, err := startBundled(ctx, p, log)
		if err != nil {
			return err
		}
		defer stopBundled(bundled)
		dsn = bundled.DSN()

		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-bundled.Exited():
				log.Error("PostgreSQL stopped while pwikit was serving")
				cancel()
			case <-ctx.Done():
			}
		}()
		defer func() {
			select {
			case <-bundled.Exited():
				if err == nil {
					err = bundled.ExitError()
				}
			default:
			}
		}()
	}

	trust, err := proxyheader.NewTrust(strings.Split(*o.trusted, ","))
	if err != nil {
		return err
	}

	assets, err := assetFS(*o.staticDir)
	if err != nil {
		return err
	}
	if assets == nil {
		log.Warn("this build carries no page assets and -static-dir is not set, so pages are served without styles and scripts")
	}

	// Asked before anything writes, so a server too old to hold the schema says
	// so instead of failing somewhere in the middle of a migration.
	found, err := backup.CheckServer(ctx, dsn)
	if err != nil {
		return err
	}
	log.Info("pwikit reached postgres", "version", backup.Describe(found))

	if !*o.noMigrate {
		result, err := migrate.Run(ctx, dsn)
		if err != nil {
			return err
		}
		if result.Adopted {
			log.Info("pwikit adopted the schema", "baseline", migrate.BaselineName)
		}
		for _, name := range result.Applied {
			log.Info("pwikit applied a migration", "name", name)
		}
		if len(result.Newer) > 0 {
			log.Warn("the database holds migrations from a newer pwikit that this one runs alongside",
				"migrations", strings.Join(result.Newer, ", "))
		}
	}
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close()

	hostsBound, err := conn.SiteHosts(ctx)
	if err != nil {
		return err
	}
	if domain, ok := o.promote(hostsBound); ok {
		mode = entry.Auto
		log.Info("pwikit serves HTTPS because a site is bound to a public domain", "domain", domain)
	}
	if *o.dev {
		log.Info("pwikit is in development mode, and only this machine can reach it", "url", "http://"+*o.listen)
	}

	notFound := http.NotFoundHandler()
	files, err := openStorage(p, cfg)
	if err != nil {
		return err
	}
	uploads, err := uploadPolicy(cfg, *o.uploadLimit, *o.storageLimit, *o.maxFile)
	if err != nil {
		return err
	}
	signer := mediaurl.Signer{Secret: []byte(*o.secret)}
	public := anonymousCanView(conn)
	pagerender.Links = &mediaurl.Linker{Set: files, Signer: signer, Files: conn, Public: public}
	mediaHandler := site.NewHostRules(conn, listenPort(*o.listen), media.New(files, conn).WithAccess(signer, public), notFound)
	resizedHandler := site.NewHostRules(conn, listenPort(*o.listen), media.NewResized(files, conn).WithAccess(signer, public), notFound)

	board := &update.Board{
		DB: conn, Settings: updates, Current: version.String(),
		BundledPostgres: bundledPostgres, Container: inContainer(),
		Dir: p.Updates(), LogPath: filepath.Join(p.Logs(), "update.log"), Started: time.Now(),
		Exposed: exposed, AsRoot: runtime.GOOS == "linux" && os.Geteuid() == 0,
		Announce: func(ctx context.Context, st db.UpdateState) {
			if err := announceRelease(ctx, conn, st, time.Now()); err != nil {
				log.Warn("pwikit could not tell the administrators about a new release", "version", st.LatestVersion, "err", err)
			}
		},
	}
	stack, err := newPageStack(conn, p, assets, notFound, trust, files, uploads,
		*o.sidecar, *o.secret, cfg, board, log)
	if err != nil {
		return err
	}
	go account.DeletionPurger(conn, log, time.Hour)(ctx)
	defer stack.close()
	// Only the page handler answers a name a person typed, so only it explains
	// an unresolved one. The rest are reached from inside a page.
	served := func(h http.Handler) http.Handler {
		return compress.New(board.Wrap(respheader.VaryCookie(site.NewHostRules(conn, listenPort(*o.listen), h, stack.unresolved))))
	}
	articles := served(stack.articles)
	codeHandler := served(stack.code)
	htmlHandler := served(stack.html)
	themeHandler := served(stack.theme)
	moduleAPI := served(stack.moduleAPI)
	preview := served(stack.preview)
	feed := served(stack.feed)
	profile := served(stack.profile)
	profileForm := served(stack.profileForm)
	reactivePages := served(stack.reactivePages)
	notifyAPI := served(stack.notifyAPI)
	subscribeAPI := served(stack.subscribeAPI)
	messageAPI := served(stack.messageAPI)
	chatAPI := served(stack.chatAPI)
	userAPI := served(stack.userAPI)
	adminAPI := served(stack.adminAPI)
	login := served(stack.login)
	logout := served(stack.logout)
	signup := served(stack.signup)
	accept := served(stack.accept)
	reset := served(stack.reset)
	tickets := served(stack.tickets)
	emailLinks := served(stack.emailLinks)
	restore := served(stack.restore)
	settings := served(stack.settings)
	adminPages := served(stack.adminPages)
	favesAPI := served(stack.favesAPI)
	ownRowsAPI := served(stack.ownRowsAPI)
	articleAPI := served(stack.articleAPI)
	allArticles := served(stack.allArticles)
	fileAPI := served(stack.fileAPI)
	sitemaps := served(sitemap.New(conn, log))

	// A system path nobody claims is a mistyped URL, not a page name, so these
	// two answer before the article handler sees them.
	goHandlers := map[string]http.Handler{
		"/-/":                        served(stack.systemMissing),
		"/pw-api/":                   notFound,
		articlepage.FramePath:        served(stack.siteFrame),
		static.Prefix:                static.New(assets, notFound),
		site.ThemePrefix:             respheader.VaryCookie(site.NewHostRules(conn, listenPort(*o.listen), site.NewThemeFiles(files), notFound)),
		media.Prefix:                 respheader.VaryCookie(mediaHandler),
		media.ResizedPrefix:          respheader.VaryCookie(resizedHandler),
		localitem.CodePrefix:         codeHandler,
		localitem.HTMLPrefix:         htmlHandler,
		localitem.ThemePrefix:        themeHandler,
		webapi.ModulesPath:           moduleAPI,
		webapi.PreviewPath:           preview,
		webapi.FeedPath:              feed,
		userpage.Prefix:              profile,
		userpage.IDPrefix:            profile,
		userpage.EditPrefix:          profileForm,
		account.LoginPath:            login,
		account.LogoutPath:           logout,
		account.SignupPath:           signup,
		account.SignupPrefix:         signup,
		account.AcceptPrefix:         accept,
		account.ResetPath:            reset,
		account.ResetPrefix:          reset,
		account.ResetConfirmPath:     reset,
		account.TicketPath:           tickets,
		account.MembershipPath:       tickets,
		account.MembershipQuizPath:   tickets,
		account.EmailPrefix:          emailLinks,
		account.RestorePrefix:        restore,
		account.SettingsPrefix:       settings,
		admin.Bare:                   adminPages,
		admin.Prefix:                 adminPages,
		userpage.FavouritesPrefix:    reactivePages,
		webapi.NotificationsPath:     notifyAPI,
		webapi.NotificationsMutePath: notifyAPI,
		webapi.SubscribePath:         subscribeAPI,
		webapi.MessagesPrefix:        messageAPI,
		// Compression and the update banner both hold the whole response back,
		// so the stream is kept out of them.
		webapi.MessagesStreamPath:       respheader.VaryCookie(site.NewHostRules(conn, listenPort(*o.listen), stack.messageAPI, stack.unresolved)),
		webapi.ChatPrefix:               chatAPI,
		webapi.ChatStreamPath:           respheader.VaryCookie(site.NewHostRules(conn, listenPort(*o.listen), stack.chatAPI, stack.unresolved)),
		webapi.UsersPath:                userAPI,
		webapi.UsersPrefix:              userAPI,
		webapi.AdminPrefix:              adminAPI,
		webapi.FavouritesPath:           favesAPI,
		webapi.RatingsPath:              ownRowsAPI,
		webapi.LikedPostsPath:           ownRowsAPI,
		webapi.MyTicketsPath:            ownRowsAPI,
		webapi.MyTicketPrefix:           ownRowsAPI,
		userpage.RatingsPrefix:          reactivePages,
		userpage.NotificationsPrefix:    reactivePages,
		userpage.NotificationsSubPrefix: reactivePages,
		userpage.MessagesPrefix:         reactivePages,
		userpage.MessagesSubPrefix:      reactivePages,
		userpage.LikedPostsPrefix:       reactivePages,
		userpage.MyTicketsPrefix:        reactivePages,
		userpage.MyTicketSubPrefix:      reactivePages,
		webapi.AllArticlesPath:          allArticles,
		webapi.ArticlesPrefix:           articleAPI,
		webapi.FilesPrefix:              fileAPI,
		sitemap.Path:                    sitemaps,
		sitemap.RobotsPath:              sitemaps,
		"/":                             articles,
	}

	mountSecrets := map[string]string{}
	for _, m := range cfg.Mounts {
		secret, err := secretfile.Ensure(p.Secrets(), m.SecretFile)
		if err != nil {
			return err
		}
		proxy, err := mount.New(mount.Config{Path: m.Path, Upstream: m.Upstream, StripPrefix: m.StripPrefix, Secret: secret, Frame: stack.frameShadow}, log)
		if err != nil {
			return err
		}
		if _, taken := goHandlers[m.Path]; taken {
			return fmt.Errorf("mount path %q is a path pwikit answers itself", m.Path)
		}
		goHandlers[m.Path] = site.NewHostRules(conn, listenPort(*o.listen), stack.resolve(proxy), stack.unresolved)
		mountSecrets[m.Path] = secret
		log.Info("mount", "path", m.Path, "upstream", m.Upstream)
	}
	if len(mountSecrets) > 0 {
		goHandlers[mount.NotifyPath] = site.NewHostRules(conn, listenPort(*o.listen), mount.NotifyHandler(mountSecrets, conn), notFound)
	}

	mux, err := routing.New(goHandlers)
	if err != nil {
		return err
	}

	log.Info("pwikit serve", "listen", *o.listen, "root", p.Root(),
		"root_source", string(p.Source()), "static_dir", *o.staticDir, "assets_embedded", staticfiles.Embedded)

	var hosts entry.Hosts
	if conn != nil {
		hosts = func(ctx context.Context, host string) error {
			known, err := conn.SiteHostExists(ctx, host)
			if err != nil {
				return err
			}
			if !known {
				return fmt.Errorf("host %q is not a site on this server", host)
			}
			return nil
		}
	} else if mode == entry.Auto {
		return errors.New("-tls=auto needs -database to know which hosts to obtain certificates for")
	}

	handler := respheader.OriginPolicy(mux)
	serving := entry.Config{
		Mode:      mode,
		Plain:     *o.listen,
		Secure:    *o.tlsListen,
		CertFile:  *o.tlsCert,
		KeyFile:   *o.tlsKey,
		CacheDir:  p.Certs(),
		Email:     *o.acmeEmail,
		Directory: *o.acmeDirectory,
		Hosts:     hosts,
		Handler:   handler,
		Logger:    log,

		OnShutdown: func() { stack.inbox.Close(); stack.rooms.Close() },
	}
	stopHealth, err := serveHealth(p, serving, conn, handler, log)
	if err != nil {
		return err
	}
	defer stopHealth()
	return entry.Serve(ctx, serving)
}

func given(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

func listenPort(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}

func assetFS(dir string) (iofs.FS, error) {
	if dir == "" {
		if staticfiles.Embedded {
			return staticfiles.Files, nil
		}
		return nil, nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("static-dir %q is not a directory", dir)
	}
	return os.DirFS(dir), nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func seedPages(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	database := fs.String("database", os.Getenv(envDatabase), "PostgreSQL connection string")
	slug := fs.String("site", "", "slug of the site to write into; needed once a database holds more than one")
	dataDir := fs.String("data-dir", "", "state directory; defaults to the directory holding the executable")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	ctx := context.Background()
	dsn, release, err := resolveDatabase(ctx, *database, *dataDir)
	if err != nil {
		return err
	}
	defer release()
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close()

	current, err := resolveSite(ctx, conn, *slug)
	if err != nil {
		return err
	}

	written, err := seed.Run(ctx, conn, current.ID)
	for _, name := range written {
		fmt.Println("wrote " + name)
	}
	if err != nil {
		return err
	}
	fmt.Printf("%d of %d pages written, the rest were already there\n", len(written), len(seed.Names()))
	return nil
}

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func createSite(args []string) error {
	fs := flag.NewFlagSet("createsite", flag.ContinueOnError)
	slug := fs.String("slug", "", "short name for the site, letters, digits, - and _")
	domain := fs.String("domain", "", "domain the pages are served on")
	mediaDomain := fs.String("media-domain", "", "domain the uploaded files are served on; defaults to -domain")
	title := fs.String("title", "", "site title")
	headline := fs.String("headline", "", "site subtitle")
	lang := fs.String("language", i18n.InstanceLanguage, "language the site speaks to visitors whose browser asks for none it has, such as en or zh-hans")
	database := fs.String("database", os.Getenv(envDatabase), "PostgreSQL connection string")
	dataDir := fs.String("data-dir", "", "state directory; defaults to the directory holding the executable")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	for name, value := range map[string]string{"slug": *slug, "domain": *domain, "title": *title, "headline": *headline} {
		if value == "" {
			return fmt.Errorf("no -%s", name)
		}
	}
	if !slugPattern.MatchString(*slug) {
		return fmt.Errorf("slug %q may only hold letters, digits, - and _", *slug)
	}
	if *mediaDomain == "" {
		mediaDomain = domain
	}
	for name, value := range map[string]string{"domain": *domain, "media-domain": *mediaDomain} {
		if !site.ValidHost(value) {
			return fmt.Errorf("-%s %q is not a host name; give the name a request arrives on, without a scheme or a path", name, value)
		}
	}
	// createsite is the first command a new instance runs, so the layout and the
	// settings file should be there to look at before serve ever starts.
	p, err := paths.New(*dataDir)
	if err != nil {
		return err
	}
	if err := prepareDataDir(p); err != nil {
		return err
	}
	bundle, err := i18n.Load(p.Locales())
	if err != nil {
		return err
	}
	if !bundle.Has(*lang) {
		return fmt.Errorf("-language %q has no translation; choose one of %s", *lang, strings.Join(bundle.Languages(), ", "))
	}
	ctx := context.Background()
	dsn, release, err := resolveDatabase(ctx, *database, *dataDir)
	if err != nil {
		return err
	}
	defer release()
	if _, err := backup.CheckServer(ctx, dsn); err != nil {
		return err
	}
	// A database nothing has started on yet has no tables to put the site in.
	result, err := migrate.Run(ctx, dsn)
	if err != nil {
		return err
	}
	if result.Adopted {
		fmt.Printf("adopted %s\n", migrate.BaselineName)
	}
	for _, name := range result.Applied {
		fmt.Printf("applied %s\n", name)
	}
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close()

	loc := bundle.Localizer(*lang)
	id, err := conn.CreateSite(ctx, db.NewSite{
		Slug: *slug, Title: *title, Headline: *headline,
		Domain: *domain, MediaDomain: *mediaDomain, Language: loc.Lang(),
		RoleNames: map[string]string{
			"admin":  loc.T("site.role-admin"),
			"member": loc.T("site.role-member"),
		},
	})
	if err != nil {
		return err
	}
	fmt.Printf("created site %s (%d) on %s\n", *slug, id, *domain)
	if !given(fs, "language") {
		fmt.Printf("site language: %s (%s). Pass -language to choose another, or change it later under Site settings in the admin panel.\n",
			bundle.Name(loc.Lang()), loc.Lang())
	}
	announceHTTPS(*domain)
	return nil
}

func migrateCommand(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	if sub != "status" && sub != "up" {
		fmt.Fprint(os.Stderr, `Usage: pwikit migrate <status|up> [-database <url>] [-data-dir <dir>]

  status  print which schema migrations the database carries
  up      apply the migrations the database is missing
`)
		return errors.New("unknown migrate subcommand")
	}
	fs := flag.NewFlagSet("migrate "+sub, flag.ContinueOnError)
	database := fs.String("database", os.Getenv(envDatabase), "PostgreSQL connection string")
	dataDir := fs.String("data-dir", "", "state directory; defaults to the directory holding the executable")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	ctx := context.Background()
	dsn, release, err := resolveDatabase(ctx, *database, *dataDir)
	if err != nil {
		return err
	}
	defer release()
	if sub == "up" {
		return migrateUp(dsn)
	}

	state, err := migrate.Status(ctx, dsn)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "STATUS\tMIGRATION")
	for _, name := range state.Applied {
		fmt.Fprintf(w, "applied\t%s\n", name)
	}
	for _, name := range state.Unknown {
		status := "newer"
		if slices.Contains(state.UnknownBreaking, name) {
			status = "newer-breaking"
		}
		fmt.Fprintf(w, "%s\t%s\n", status, name)
	}
	for _, name := range state.Pending {
		status := "pending"
		if state.Adoptable && name == migrate.BaselineName {
			status = "existing"
		}
		fmt.Fprintf(w, "%s\t%s\n", status, name)
	}
	return w.Flush()
}

func migrateUp(dsn string) error {
	result, err := migrate.Run(context.Background(), dsn)
	if err != nil {
		return err
	}
	if result.Adopted {
		fmt.Printf("adopted %s\n", migrate.BaselineName)
	}
	for _, name := range result.Applied {
		fmt.Printf("applied %s\n", name)
	}
	if !result.Adopted && len(result.Applied) == 0 {
		fmt.Println("already up to date")
	}
	return nil
}

func printModules() error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MODULE\tBODY\tSTATUS")
	for _, info := range module.All() {
		status := "pending"
		switch {
		case info.Removed:
			status = "removed"
		case module.Ported(info.Name):
			status = "ported"
		}
		fmt.Fprintf(w, "%s\t%t\t%s\n", info.Name, info.HasContent, status)
	}
	return w.Flush()
}

func resolveSite(ctx context.Context, conn *db.DB, slug string) (*db.Site, error) {
	if slug != "" {
		found, err := conn.SiteBySlug(ctx, slug)
		if errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("no site with slug %q", slug)
		}
		return found, err
	}
	slugs, err := conn.SiteSlugs(ctx)
	if err != nil {
		return nil, err
	}
	switch len(slugs) {
	case 0:
		return nil, errors.New("this database holds no site, make one with createsite")
	case 1:
		return conn.SiteBySlug(ctx, slugs[0])
	}
	return nil, fmt.Errorf("this database holds %d sites, name one with -site", len(slugs))
}

func siteCommand(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	if sub != "list" && sub != "rebind" && sub != "delete" && sub != "limits" {
		fmt.Fprint(os.Stderr, `Usage: pwikit site <list|rebind|delete|limits> [options]

  list    print the slug and the two domains of every site
  rebind  point a site at another domain, for when the stored one cannot be reached
  delete  delete a site and everything on it, after offering a backup
  limits  print or set how large an upload may be and how much a site may hold

Options for rebind:
  -slug          site to rebind
  -domain        domain the pages are served on
  -media-domain  domain the uploaded files are served on; defaults to -domain

Options for delete:
  -slug          site to delete
  -yes           back the site up and delete it without asking

Options for limits:
  -slug          site to show or change; left out, every site is shown
  -max-file      largest file one upload may carry, such as 100MB; 0 for no ceiling
  -quota         how much the site's files may take together, such as 10GB; 0 for no ceiling
  -clear         forget what was set here, so pwikit.toml decides again
`)
		return errors.New("unknown site subcommand")
	}
	fs := flag.NewFlagSet("site "+sub, flag.ContinueOnError)
	slug := fs.String("slug", "", "site to rebind or delete")
	domain := fs.String("domain", "", "domain the pages are served on")
	mediaDomain := fs.String("media-domain", "", "domain the uploaded files are served on; defaults to -domain")
	maxFile := fs.String("max-file", "", "largest file one upload may carry; 0 for no ceiling")
	siteQuota := fs.String("quota", "", "how much the site's files may take together; 0 for no ceiling")
	clearLimits := fs.Bool("clear", false, "forget the limits set from the command line")
	yes := fs.Bool("yes", false, "with delete, back the site up and delete it without asking")
	database := fs.String("database", os.Getenv(envDatabase), "PostgreSQL connection string")
	dataDir := fs.String("data-dir", "", "state directory; defaults to the directory holding the executable")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	ctx := context.Background()
	dsn, release, err := resolveDatabase(ctx, *database, *dataDir)
	if err != nil {
		return err
	}
	defer release()
	conn, err := db.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close()

	if sub == "list" {
		return listSites(ctx, conn)
	}
	if sub == "delete" {
		return deleteSite(ctx, conn, dsn, *dataDir, *slug, *yes)
	}
	if sub == "limits" {
		return siteLimits(ctx, conn, *dataDir, *slug, limitChange{maxFile: *maxFile, siteQuota: *siteQuota, clear: *clearLimits})
	}
	return rebindSite(ctx, conn, *slug, *domain, *mediaDomain)
}

func listSites(ctx context.Context, conn *db.DB) error {
	slugs, err := conn.SiteSlugs(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SLUG\tDOMAIN\tMEDIA DOMAIN")
	for _, slug := range slugs {
		s, err := conn.SiteBySlug(ctx, slug)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", s.Slug, s.Domain, s.MediaDomain)
	}
	return w.Flush()
}

func rebindSite(ctx context.Context, conn *db.DB, slug, domain, mediaDomain string) error {
	if slug == "" || domain == "" {
		return errors.New("rebind needs -slug and -domain")
	}
	if mediaDomain == "" {
		mediaDomain = domain
	}
	for name, value := range map[string]string{"domain": domain, "media-domain": mediaDomain} {
		if !site.ValidHost(value) {
			return fmt.Errorf("-%s %q is not a host name; give the name a request arrives on, without a scheme or a path", name, value)
		}
	}
	before, err := conn.SiteBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("no site with slug %q", slug)
		}
		return err
	}
	if err := conn.SetSiteHosts(ctx, slug, domain, mediaDomain); err != nil {
		return err
	}
	fmt.Printf("%s: %s -> %s\n", slug, before.Domain, domain)
	fmt.Printf("%s: %s -> %s (media)\n", slug, before.MediaDomain, mediaDomain)
	announceHTTPS(domain)
	return nil
}

func announceHTTPS(domain string) {
	if site.PublicHost(domain) {
		fmt.Printf("https://%s answers once pwikit serve starts, or restarts if it is already running\n", domain)
	}
}

var instanceCommands = map[string]bool{
	"migrate": true, "createsite": true, "site": true, "admin": true, "user": true,
	"backup": true, "seed": true, "import": true, "reindex": true, "storage": true,
}

func dataDirArg(args []string) string {
	for i, arg := range args {
		if arg == "--" {
			break
		}
		for _, name := range []string{"-data-dir", "--data-dir"} {
			if arg == name && i+1 < len(args) {
				return args[i+1]
			}
			if value, ok := strings.CutPrefix(arg, name+"="); ok {
				return value
			}
		}
	}
	return ""
}
