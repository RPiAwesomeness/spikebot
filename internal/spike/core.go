package spike

import (
	"fmt"

	dg "github.com/bwmarrin/discordgo"
	cmds "github.com/philflip12/spikebot/internal/commands"
	log "github.com/sirupsen/logrus"
)

type spikeSession struct {
	*dg.Session

	serverIDs []string
}

// Connects to the discord server and starts spike using the specified botToken
func StartSpikeSession(botToken string, serverId string) *spikeSession {
	// Configure the logging of discord go
	dg.Logger = func(msgL, caller int, format string, a ...any) {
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
	session, err := dg.New(fmt.Sprintf("Bot %s", botToken))
	if err != nil {
		log.Fatalf("Error creating Discord session: %v", err)
	}

	// Set the bot permission requirements ("guild" is the develement equivalent of "server")
	session.Identify.Intents = dg.IntentGuildMessages | dg.IntentGuilds | dg.IntentGuildMembers

	session.AddHandler(cmds.OnInteractionCreate)

	// Open a websocket connection to Discord and begin listening.
	if err = session.Open(); err != nil {
		log.Fatalf("Error opening connection: %v", err)
	}

	return &spikeSession{
		Session:   session,
		serverIDs: []string{serverId},
	}

}

func (s *spikeSession) RegisterCommmands(cmds []*dg.ApplicationCommand) error {
	for _, serverID := range s.serverIDs {
		_, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, serverID, cmds)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *spikeSession) DeregisterCommands() {
	for _, serverID := range s.serverIDs {
		s.ApplicationCommandBulkOverwrite(s.State.User.ID, serverID, nil)
	}
}
