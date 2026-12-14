-- A twt gone from its feed, deleted or edited, was kept here whole, only
-- out of sight. Now what it said goes with it. Its hash and its place in
-- the conversation stay: the twts that answer it thread by them.

UPDATE twts SET text = '' WHERE present = 0;
DELETE FROM mentions WHERE twt_id IN (SELECT id FROM twts WHERE present = 0);
