-- Pod domains: domains an admin adds for everyone on the pod. Each serves
-- the feed of whoever chooses it at /~nick/twtxt.txt, as the pod's own
-- address does, and their feed lists that address. A host is a pod domain
-- or someone's own domain (domains), never both.
CREATE TABLE pod_domains (
	host TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL
) WITHOUT ROWID;

-- Who uses which pod domain.
CREATE TABLE pod_domain_users (
	host TEXT NOT NULL REFERENCES pod_domains(host) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (host, user_id)
) WITHOUT ROWID;
CREATE INDEX pod_domain_users_user ON pod_domain_users(user_id);
