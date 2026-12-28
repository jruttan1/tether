CREATE TABLE IF NOT EXISTS sessions (
	id TEXT NOT NULL PRIMARY KEY,
	project TEXT NOT NULL,
	branch TEXT,
	started_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS transcript (
	uuid TEXT NOT NULL,
	position INTEGER NOT NULL,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	time TEXT NOT NULL,
	source TEXT NOT NULL,
	kind TEXT NOT NULL,
	tool TEXT,
	content TEXT NOT NULL,
	is_error INTEGER NOT NULL DEFAULT 0,
	agent_id TEXT,
	branch TEXT,
	call_id TEXT,
	PRIMARY KEY (uuid, position)
);

CREATE TABLE IF NOT EXISTS memory (
	id INTEGER PRIMARY KEY,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	record_uuid TEXT NOT NULL,
	kind TEXT,
	content TEXT NOT NULL,
	source TEXT NOT NULL,
	branch TEXT,
	files TEXT NOT NULL,
	created_at TEXT NOT NULL,
	retired_at TEXT
);

CREATE TABLE IF NOT EXISTS memory_link (
	memory_id INTEGER NOT NULL REFERENCES memory(id) ON DELETE CASCADE,
	file TEXT NOT NULL,
	function TEXT NOT NULL DEFAULT '',
	fingerprint TEXT NOT NULL,
	code TEXT NOT NULL,
	PRIMARY KEY (memory_id, file, function)
);

CREATE TABLE IF NOT EXISTS retrieval (
	memory_id INTEGER NOT NULL REFERENCES memory(id) ON DELETE CASCADE,
	session_id TEXT NOT NULL,
	time TEXT NOT NULL,
	event TEXT NOT NULL,
	score REAL NOT NULL,
	outcome TEXT NOT NULL
);

CREATE VIRTUAL TABLE IF NOT EXISTS memory_text USING fts5(content, content='memory', content_rowid='id');

CREATE TRIGGER IF NOT EXISTS memory_text_insert AFTER INSERT ON memory BEGIN
	INSERT INTO memory_text (rowid, content) VALUES (new.id, new.content);
END;

CREATE TRIGGER IF NOT EXISTS memory_text_delete AFTER DELETE ON memory BEGIN
	INSERT INTO memory_text (memory_text, rowid, content) VALUES ('delete', old.id, old.content);
END;

CREATE TRIGGER IF NOT EXISTS memory_text_update AFTER UPDATE OF content ON memory WHEN old.content <> new.content BEGIN
	INSERT INTO memory_text (memory_text, rowid, content) VALUES ('delete', old.id, old.content);
	INSERT INTO memory_text (rowid, content) VALUES (new.id, new.content);
END;

CREATE INDEX IF NOT EXISTS retrieval_by_session ON retrieval(session_id, memory_id);
CREATE INDEX IF NOT EXISTS retrieval_by_memory ON retrieval(memory_id);
CREATE INDEX IF NOT EXISTS transcript_by_session ON transcript(session_id);
CREATE UNIQUE INDEX IF NOT EXISTS memory_by_record ON memory(session_id, record_uuid);
CREATE INDEX IF NOT EXISTS memory_link_by_code ON memory_link(file, function);
