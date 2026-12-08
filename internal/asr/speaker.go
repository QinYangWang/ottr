package asr

import (
	"errors"
	"strings"
)

// speakerNames returns the per-recording display names stored in speaker_label
// for mediaID, keyed by the 1-based speaker ID on segments.
func (s *Service) speakerNames(mediaID int64) (map[int]string, error) {
	db, err := s.store()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT speaker, name FROM speaker_label WHERE media_id = ?`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[int]string{}
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if name != "" {
			names[id] = name
		}
	}
	return names, rows.Err()
}

// RenameSpeakerIn sets the display name for speakerID on one recording.
func (s *Service) RenameSpeakerIn(mediaID int64, speakerID int, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("speaker name cannot be empty")
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO speaker_label (media_id, speaker, name) VALUES (?, ?, ?)
		ON CONFLICT(media_id, speaker) DO UPDATE SET name = excluded.name`,
		mediaID, speakerID, name)
	return err
}
