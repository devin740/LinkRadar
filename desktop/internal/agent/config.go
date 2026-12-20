package agent

import (
	"github.com/devin740/LinkRadar/internal/clientapi/wire"
	"github.com/devin740/LinkRadar/internal/config"
	"time"
)

func defaults() *config.Config {
	return &config.Config{WorkersBackground: 2, WorkersInteractive: 2, WorkersCheck: 1, WorkersMaintenance: 1,
		LeaseDuration: 2 * time.Minute, AutoPublish: true, HideAdult: true, FetchMaxBytes: 8 << 20, UserAgent: "LinkRadar Desktop/" + wire.Version,
		RawSampleMaxRows: 200, RetainRunsDays: 30, RetainEventsDays: 14, RetainJobsDays: 30, CheckInterval: 7 * 24 * time.Hour, CheckBatch: 20,
		SearchTaskBudget: 90 * time.Second, OnlineSearchPerMinute: 20, LocalSearchPerMinute: 120, LLMProvider: "none"}
}
