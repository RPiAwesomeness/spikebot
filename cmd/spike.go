package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	log "github.com/sirupsen/logrus"

	"github.com/joho/godotenv"
	"github.com/philflip12/spikebot/internal/cli"
	cmds "github.com/philflip12/spikebot/internal/commands"
	"github.com/philflip12/spikebot/internal/spike"
)

const (
	logTimeStampFmt    = "06-01-02 15:04:05" // YYMMDD HH:MM:SS
	defaultLogLevelStr = "info"
	usageDialogFmtStr  = `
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

// Blocks until a kill signal is sent to the program
func waitForKillSig() {
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM)
	<-sc
}

func main() {
	args := parseFlags()

	// Only accept commands from specified servers and channels
	cmds.SetServerIDs([]string{args.serverId})
	cmds.SetChannelIDs(args.channelIds)

	// Start spike and set the servers it will respond to commands from
	spike := spike.StartSpikeSession(args.botToken, args.serverId)
	defer spike.Close()

	// Register commands for the servers previously specified
	if err := spike.RegisterCommmands(cmds.CommandList); err != nil {
		log.Info(err)
		return
	}
	// Remove all registered commands from the servers when spike stops running.
	defer spike.DeregisterCommands()

	cli.Splash()
	fmt.Println("Press CTRL-C to stop Spike")

	log.Debugf("Guild: %s, Channels: %q, Token: %s\n", args.serverId, args.channelIds, args.botToken)

	if msg, err := spike.ChannelMessageSend(args.channelIds[0], "🏐 Game on!"); err != nil {
		log.Warnf("Failed to send online msg %s", err.Error())
	} else if ch, err := spike.Channel(msg.ChannelID); err != nil {
		log.Warnf("Failed to retrieve details for online msg: %s", err.Error())
	} else {
		log.Infof("Sent %q to %s", msg.Content, ch.Name)
	}

	waitForKillSig()

	log.Info("Game, set, match 👋")
}

// Reads the command line flags for running the "Spike" discord bot.
// Kills the program on error or help request.
func parseFlags() programArgs {
	var logLevelStr string
	var botTokenPath string
	var serverIDPath string
	var channelIDPath string
	flag.StringVar(&botTokenPath, "t", "", "default bot token")
	flag.StringVar(&serverIDPath, "s", "", "discord server ID to connect to")
	flag.StringVar(&channelIDPath, "c", "", "channel IDs to connect to within server, comma-separated")
	flag.StringVar(&logLevelStr, "l", defaultLogLevelStr, "log level [debug, info, warn, error, fatal]")
	// flag.Usage = func() {
	// 	log.Fatalf(usageDialogFmtStr, defaultLogLevelStr, defaultBotTokenPath, defaultServerIdPath, defaultChannelIDsPath)
	// }
	flag.Parse()

	// if printHelp {
	// 	fmt.Println(flag.Us)
	// 	log.Infof(usageDialogFmtStr, defaultLogLevelStr, defaultBotTokenPath, defaultServerIdPath, defaultChannelIDsPath)
	// 	os.Exit(0)
	// }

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

func init() {
	// Try to enable colored printing to terminal
	cli.EnableTerminalColor()
	// Set the logrus logging formatter
	log.SetFormatter(&log.TextFormatter{
		ForceColors:     true,
		FullTimestamp:   true,
		TimestampFormat: logTimeStampFmt,
	})
}
