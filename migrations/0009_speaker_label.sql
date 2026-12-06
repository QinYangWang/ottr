-- A name given to a speaker who is no voice in the library: a recording
-- transcribed without the diarization models (every line speaker 0), or a
-- voice since forgotten. It holds for that recording only.
CREATE TABLE speaker_label (
    media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
    speaker INTEGER NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (media_id, speaker)
);
