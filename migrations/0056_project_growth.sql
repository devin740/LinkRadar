CREATE INDEX repos_growth_ties ON repos(id) INCLUDE (stars) WHERE NOT is_fork;
CREATE INDEX repos_rising_window ON repos(gh_created_at) INCLUDE (stars,id) WHERE NOT is_fork AND NOT archived;

-- Store only changes between consecutive observations. Summing steps whose
-- BOTH endpoints are in the window equals last minus first, including drops.
-- A single observation, a gap longer than a week, or a flat pair contributes
-- nothing. The date cutoff stays in the read query so midnight needs no job.
CREATE TABLE repo_star_steps (
    repo_id bigint NOT NULL,
    day date NOT NULL,
    prior_day date NOT NULL,
    delta int NOT NULL,
    PRIMARY KEY (repo_id,day)
);
CREATE VIEW repo_observed_steps AS
SELECT repo_id,day,lag(day) OVER w AS prior_day,stars-lag(stars) OVER w AS delta
FROM repo_star_history WINDOW w AS (PARTITION BY repo_id ORDER BY day);

-- Refresh only the repository whose observation changed. This also handles
-- out-of-order imports, corrections and cascading deletion of a repository.
CREATE FUNCTION refresh_repo_star_steps() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE target_id bigint;
BEGIN
    IF TG_OP='UPDATE' AND OLD IS NOT DISTINCT FROM NEW THEN RETURN NULL; END IF;
    FOR target_id IN SELECT DISTINCT unnest(ARRAY[OLD.repo_id,NEW.repo_id]) LOOP
        IF target_id IS NULL THEN CONTINUE; END IF;
        DELETE FROM repo_star_steps WHERE repo_id=target_id;
        INSERT INTO repo_star_steps SELECT * FROM repo_observed_steps
        WHERE repo_id=target_id AND delta<>0 AND day-prior_day<=7;
    END LOOP;
    RETURN NULL;
END
$$;
CREATE TRIGGER repo_history_steps AFTER INSERT OR UPDATE OR DELETE ON repo_star_history
FOR EACH ROW EXECUTE FUNCTION refresh_repo_star_steps();
INSERT INTO repo_star_steps SELECT * FROM repo_observed_steps WHERE delta<>0 AND day-prior_day<=7;
ANALYZE repo_star_steps;
