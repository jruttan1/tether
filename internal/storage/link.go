package storage

import "encoding/json"

const insertLink = "INSERT INTO memory_link (memory_id, file, function, fingerprint, code) VALUES (?, ?, ?, ?, ?)"

const selectUnlinked = `
SELECT record_uuid, id FROM memory
WHERE session_id = ? AND files <> '[]' AND NOT EXISTS (SELECT 1 FROM memory_link WHERE memory_id = id)`

const selectLinks = `
SELECT memory_id, file, function, fingerprint, code FROM memory_link
WHERE memory_id IN (SELECT value FROM json_each(?))
ORDER BY file, function`

// Link is code a memory depends on, with an empty Function for a whole file and an empty Fingerprint if the old code isn't known.
type Link struct {
	File        string
	Function    string
	Fingerprint string
	Code        string
}

// Unlinked returns the IDs of a session's memories that touched files but have no links yet, by RecordUUID.
func (s *Store) Unlinked(sessionID string) (map[string]int64, error) {
	rows, err := s.db.Query(selectUnlinked, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]int64{}
	for rows.Next() {
		var record string
		var id int64
		if err := rows.Scan(&record, &id); err != nil {
			return nil, err
		}
		ids[record] = id
	}
	return ids, rows.Err()
}

// StoreLinks saves the links of memories that have none, by memory ID, or nothing if any of them fails.
func (s *Store) StoreLinks(links map[int64][]Link) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, all := range links {
		for _, l := range all {
			if _, err := tx.Exec(insertLink, id, l.File, l.Function, l.Fingerprint, l.Code); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Links returns the links of the memories with these IDs, by memory ID.
func (s *Store) Links(ids []int64) (map[int64][]Link, error) {
	list, err := json.Marshal(append([]int64{}, ids...))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(selectLinks, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := map[int64][]Link{}
	for rows.Next() {
		var id int64
		var l Link
		if err := rows.Scan(&id, &l.File, &l.Function, &l.Fingerprint, &l.Code); err != nil {
			return nil, err
		}
		links[id] = append(links[id], l)
	}
	return links, rows.Err()
}
