package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/devin740/LinkRadar/internal/metadata"
	"github.com/devin740/LinkRadar/internal/registry"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only bootstrap empty local registries. The single-instance lock is held
// before opening the database and the dispatcher isn't accepting writes yet.
// A withdrawn batch counts as initialized, so it stays withdrawn after restart.
func seedRegistry(ctx context.Context, pool *pgxpool.Pool) error {
	var initialized bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM registry_batches)").Scan(&initialized); err != nil || initialized {
		return err
	}
	type entry struct {
		ID        string              `json:"id"`
		Name      string              `json:"name"`
		Mode      string              `json:"mode"`
		Homepage  string              `json:"homepage"`
		Group     string              `json:"group"`
		Providers []map[string]string `json:"providers,omitempty"`
	}
	var records []entry
	for _, line := range strings.Split(strings.TrimSpace(metadata.Inventory()), "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		rec := entry{ID: fields[0], Mode: fields[1], Name: fields[2], Homepage: "https://" + fields[2] + "/", Group: "builtin"}
		for i, source := range []string{"DataCite", "OpenAlex"} {
			if fields[i+3] == "-" {
				continue
			}
			for _, id := range strings.Split(fields[i+3], ",") {
				rec.Providers = append(rec.Providers, map[string]string{"source": source, "id": id})
			}
		}
		records = append(records, rec)
	}
	raw, err := json.Marshal(map[string]any{"schema": "LinkRadar.source-catalog/1.0", "records": records})
	if err != nil {
		return err
	}
	_, err = registry.Import(ctx, pool, bytes.NewReader(raw), true)
	return err
}
