-- 488.run answers 429 at one request per 2 s; 4 s keeps it below its limit.
UPDATE sources SET request_interval_ms=4000 WHERE id='488run' AND request_interval_ms=2000;
