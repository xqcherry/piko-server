package server

const mediaTables = `
 ALTER TABLE libraries ADD COLUMN root_key TEXT NOT NULL DEFAULT '';
 CREATE TABLE items (
 id TEXT PRIMARY KEY, library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
 parent TEXT NOT NULL, rel TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL,
 size INTEGER NOT NULL, mtime INTEGER NOT NULL, version TEXT NOT NULL,
 duration INTEGER NOT NULL,width INTEGER NOT NULL,height INTEGER NOT NULL,
 UNIQUE(library_id,rel)
 );
 CREATE INDEX folder_items ON items(parent,kind,name,id);
 CREATE INDEX recursive_items ON items(library_id,kind,rel);
 CREATE TABLE covers(
 id TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
 version TEXT NOT NULL, jpeg BLOB NOT NULL, used INTEGER NOT NULL
 );
 CREATE INDEX cover_age ON covers(used,id);
 CREATE TABLE usage(used INTEGER NOT NULL);
 INSERT INTO usage VALUES(0);
 CREATE TRIGGER add_usage AFTER INSERT ON covers BEGIN UPDATE usage SET used=used+length(NEW.jpeg); END;
 CREATE TRIGGER remove_usage AFTER DELETE ON covers BEGIN UPDATE usage SET used=used-length(OLD.jpeg); END;
`
