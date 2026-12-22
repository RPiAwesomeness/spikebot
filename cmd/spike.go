package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	dg "github.com/bwmarrin/discordgo"
	"github.com/joho/godotenv"
	cmds "github.com/philflip12/spikebot/internal/commands"
	log "github.com/sirupsen/logrus"
)

const (
	logTimeStampFmt       = "06-01-02 15:04:05" // YYMMDD HH:MM:SS
	defaultBotTokenPath   = "./.env/BotToken"
	defaultServerIDsPath  = "./.env/ServerIDs"
	defaultChannelIDsPath = "./.env/ChannelIDs"
	defaultLogLevelStr    = "info"
	usageDialogFmtStr     = `
    SpikeBot [Options...]

    Options:
        -h                Print this help dialog
        -l LOG_LEVEL      Set program to print logs of LOG_LEVEL and higher
        -t TOKEN_PATH     Set the bot token file path to TOKEN_PATH
        -s SERVER_PATH    Set the server-id file path to SERVER_PATH
        -c CHANNEL_PATH   Set the channel-id file path to CHANNEL_PATH

    Log Levels:
        [debug, info, warn, error, fatal]

    Default Options: [SpikeBot -l "%s" -t "%s" -s "%s" -c "%s"]
`
)

type programArgs struct {
	botToken   string
	serverId   string
	channelIds []string
}

func main() {
	// Try to enable colored printing to terminal
	enableTerminalColor()
	// Set the logrus logging formatter
	log.SetFormatter(&log.TextFormatter{
		ForceColors:     true,
		FullTimestamp:   true,
		TimestampFormat: logTimeStampFmt,
	})

	args := parseFlags()

	// Only accept commands from specified servers and channels
	cmds.SetServerIDs([]string{args.serverId})
	cmds.SetChannelIDs(args.channelIds)

	// Start spike and set the servers it will respond to commands from
	spike := startSpikeSession(args.botToken, []string{args.serverId})
	defer spike.Close()

	// Register commands for the servers previously specified
	if err := spike.registerCommmands(cmds.CommandList); err != nil {
		log.Info(err)
		return
	}
	// Remove all registered commands from the servers when spike stops running.
	defer spike.deregisterCommands()

	fmt.Print(spikeAscii)
	log.Info("Press CTRL-C to stop Spike")

	waitForKillSig()
	log.Info("Closing Spike")
}

// Reads the command line flags for running the "Spike" discord bot.
// Kills the program on error or help request.
func parseFlags() programArgs {
	var printHelp bool
	var logLevelStr string
	var botTokenPath string
	var serverIDPath string
	var channelIDPath string
	flag.BoolVar(&printHelp, "h", false, "")
	flag.StringVar(&botTokenPath, "t", defaultBotTokenPath, "h")
	flag.StringVar(&serverIDPath, "s", defaultServerIDsPath, "")
	flag.StringVar(&channelIDPath, "c", defaultChannelIDsPath, "")
	flag.StringVar(&logLevelStr, "l", defaultLogLevelStr, "")
	flag.Usage = func() {
		log.Fatalf(usageDialogFmtStr, defaultLogLevelStr, defaultBotTokenPath, defaultServerIDsPath, defaultChannelIDsPath)
	}
	flag.Parse()

	if printHelp {
		if printHelp {
			log.Infof(usageDialogFmtStr, defaultLogLevelStr, defaultBotTokenPath, defaultServerIDsPath, defaultChannelIDsPath)
		}
		os.Exit(0)
	}

	// Set log level according to provided flag or default to info
	setLogLevel(logLevelStr)

	if err := godotenv.Load(); err != nil {
		// Do nothing - we have default values
	}

	// Get bot token, server ID, and channel IDs
	botToken := os.Getenv("BOT_TOKEN")
	if botToken == "" {
		log.Error("Must set a Discord server ID")
		os.Exit(1)
	}
	serverId := os.Getenv("SERVER_ID")
	if serverId == "" {
		log.Error("Must set a Discord server ID")
		os.Exit(1)
	}

	rawChannelIds := os.Getenv("CHANNEL_IDS")
	if rawChannelIds == "" {
		log.Error("Must set a Discord server ID")
		os.Exit(1)
	}

	channelIds := []string{}
	for _, line := range strings.Split(rawChannelIds, "\n") {
		channelIds = append(channelIds, line)
	}

	return programArgs{
		botToken:   string(botToken),
		serverId:   serverId,
		channelIds: channelIds,
	}
}

// Parses the log level flag to set the program's log level
// Kills the program on invalid log level string
func setLogLevel(levelStr string) {
	switch levelStr {
	case "debug":
		log.SetLevel(log.DebugLevel)
	case "info":
		log.SetLevel(log.InfoLevel)
	case "warn":
		log.SetLevel(log.WarnLevel)
	case "error":
		log.SetLevel(log.ErrorLevel)
	case "fatal":
		log.SetLevel(log.FatalLevel)
	default:
		log.Fatalf("Invalid log level provided '%s'", levelStr)
	}
}

type spikeSession struct {
	*dg.Session
	serverIDs []string
}

// Connects to the discord server and starts spike using the specified botToken
func startSpikeSession(botToken string, serverIDs []string) *spikeSession {
	// Configure the logging of discord go
	dg.Logger = func(msgL, caller int, format string, a ...interface{}) {
		// Start any logs from the Discord Go library with "[DG]"
		format = fmt.Sprintf("[DG] %s", format)

		switch msgL {
		case dg.LogDebug:
			log.Debugf(format, a...)
		case dg.LogInformational:
			log.Infof(format, a...)
		case dg.LogWarning:
			log.Warnf(format, a...)
		case dg.LogError:
			log.Errorf(format, a...)
		}
	}

	// Create a new Discord session using the provided bot token.
	session, err := dg.New("Bot " + botToken)
	if err != nil {
		log.Fatalf("Error creating Discord session: %v", err)
	}

	// Set the bot permission requirements ("guild" is the develement equivalent of "server")
	session.Identify.Intents = dg.IntentGuildMessages | dg.IntentGuilds | dg.IntentGuildMembers

	session.AddHandler(cmds.OnInteractionCreate)

	// Open a websocket connection to Discord and begin listening.
	err = session.Open()
	if err != nil {
		log.Fatalf("Error opening connection: %v", err)
	}

	return &spikeSession{
		Session:   session,
		serverIDs: serverIDs,
	}

}

func (s *spikeSession) registerCommmands(cmds []*dg.ApplicationCommand) error {
	for _, serverID := range s.serverIDs {
		_, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, serverID, cmds)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *spikeSession) deregisterCommands() {
	for _, serverID := range s.serverIDs {
		s.ApplicationCommandBulkOverwrite(s.State.User.ID, serverID, nil)
	}
}

// blocks until a kill signal is sent to the program such as "CTRL-C"
func waitForKillSig() {
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM)
	<-sc
}

// Colors
var (
	white    = "\x1b[0m"
	gradient = []string{
		"\x1b[38;2;255;30;15m",
		"\x1b[38;2;253;40;15m",
		"\x1b[38;2;251;50;15m",
		"\x1b[38;2;249;60;15m",
		"\x1b[38;2;247;70;15m",
		"\x1b[38;2;245;80;15m",
		"\x1b[38;2;243;90;15m",
		"\x1b[38;2;241;100;15m",
		"\x1b[38;2;239;110;15m",
		"\x1b[38;2;237;120;15m",
	}
)

var spikeAscii = `
` + gradient[0] + `         @@@@@@             @@@@@@   @@@@@@@   @@@  @@@  @@@  @@@@@@@@            @@@@@@
` + gradient[1] + `     @@@    @@  @@@        @@@@@@@   @@@@@@@@  @@@  @@@  @@@  @@@@@@@@        @@@    @@  @@@
` + gradient[2] + `   @@   @@    @@   @@      !@@       @@!  @@@  @@!  @@!  !@@  @@!           @@   @@    @@   @@
` + gradient[3] + `  @    @@ @@    @@   @     !@!       !@!  @!@  !@!  !@!  @!!  !@!          @    @@ @@    @@   @
` + gradient[4] + ` @   @@    @@@    @   @    !!@@!!    @!@@!@!   !!@  @!@@!@!   @!!!:!      @   @@    @@@    @   @
` + gradient[5] + ` @  @    @@   @@@  @  @     !!@!!!   !!@!!!    !!!  !!@!!!    !!!!!:      @  @    @@   @@@  @  @
` + gradient[6] + `  @@    @@@      @@@@@          !:!  !!:       !!:  !!: :!!   !!:          @@    @@@      @@@@@
` + gradient[7] + `   @@  @   @@@     @@          !:!   :!:       :!:  :!:  !:!  :!:           @@  @   @@@     @@
` + gradient[8] + `     @@@      @@@@@        :::: ::    ::        ::   ::  :::   :: ::::        @@@      @@@@@
` + gradient[9] + `         @@@@@@            :: : :     :        :     :   :::  : :: ::             @@@@@@
` + white + `
`
