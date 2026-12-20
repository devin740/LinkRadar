package search

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// Only annotate published IDs on this page, inside the listing snapshot.
// Native verification requires both durable provenance and verified metadata.
func annotateCards(ctx context.Context, tx pgx.Tx, cards []Card, f Filter) error {
	byID := make(map[int64]*Card, len(cards))
	ids := make([]int64, 0, len(cards))
	for i := range cards {
		c := &cards[i]
		byID[c.ID] = c
		ids = append(ids, c.ID)
	}
	rows, err := tx.Query(ctx, `SELECT r.id,
 coalesce(r.meta->>'upstream'='native-dht' AND r.meta ? 'metadata_fetched_at' AND EXISTS
 (SELECT FROM resource_links l JOIN link_occurrences o ON o.link_id=l.id
 WHERE l.resource_id=r.id AND l.status='active' AND l.check_state<>'invalid'
 AND o.source_id='native-dht' AND l.provider='magnet'),false),
 (SELECT max(e.observed_at) FROM search_evidence e JOIN resource_links l ON e.link_id=l.id
 WHERE e.task_id=nullif($2,'')::uuid AND e.version<=$3 AND l.status='active'
 AND l.check_state<>'invalid' AND l.resource_id=r.id)
 FROM resources r WHERE r.id=ANY($1)`, ids, f.HybridTask, f.Version)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var c Card
		if err = rows.Scan(&id, &c.NativeVerified, &c.Observed); err != nil {
			return err
		}
		card := byID[id]
		card.NativeVerified, card.Observed = c.NativeVerified, c.Observed
		card.Origin = "本机收录库"
		if card.Observed != nil {
			card.Origin = "本轮复核"
			if !card.FirstSeen.Before(f.Before) {
				card.Origin = "本轮发现"
				card.TaskID, card.Round, card.Version = f.HybridTask, true, f.Version
				card.FirstSeen = *card.Observed
			}
		}
	}
	return rows.Err()
}
