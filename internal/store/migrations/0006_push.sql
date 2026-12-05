-- Web Push: each browser where a person turned notifications on. The pod
-- sends to its endpoint, encrypted to its keys, signed with the pod's VAPID
-- key (pod_kv "vapid").
CREATE TABLE push_subscriptions (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	endpoint TEXT NOT NULL UNIQUE,
	p256dh TEXT NOT NULL,
	auth TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX push_subscriptions_user ON push_subscriptions(user_id, created_at);
