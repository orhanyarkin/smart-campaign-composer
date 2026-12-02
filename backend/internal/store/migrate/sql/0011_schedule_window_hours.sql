-- 0011 schedule window in hours: the 7-day bound of a send time (B-1, D-29) as the API
-- counts it, 168 hours. A calendar-day interval follows the session's time zone, so
-- across a clock change it would be 167 or 169 hours and could refuse a time the API
-- took (the slice-reviewer's m3). 0010 holds the first form; migrations only go forward
-- (D-11).
ALTER TABLE approvals DROP CONSTRAINT approvals_send_at_window;
ALTER TABLE approvals ADD CONSTRAINT approvals_send_at_window CHECK (
	send_at IS NULL
	OR (send_at >= approved_at + interval '5 minutes' AND send_at <= approved_at + interval '168 hours'));
