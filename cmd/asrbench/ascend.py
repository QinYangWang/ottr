"""Optional one-time ASCEND (CC BY-SA 4.0) test split import for asrbench."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import tempfile
import urllib.request

URL = "https://huggingface.co/datasets/CAiRE/ASCEND/resolve/main/main/test-00000-of-00001.parquet"
SHA = "a4c81d2b5ed6124f052089a695972808c16e0ce0c365ec9773c5d1a8fcf043a7"


def parquet(cache):
    cache.mkdir(parents=True, exist_ok=True)
    path = cache / "ascend-test.parquet"
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        src = path
        if not path.exists():
            src = Path(tmp) / "test.parquet"
            with urllib.request.urlopen(URL, timeout=120) as response, src.open("wb") as out:
                shutil.copyfileobj(response, out)
        with src.open("rb") as f:
            digest = hashlib.sha256()
            for chunk in iter(lambda: f.read(1024 * 1024), b""):
                digest.update(chunk)
        if digest.hexdigest() != SHA:
            raise ValueError(f"unexpected ASCEND SHA-256 for {src}")
        if src != path:
            os.replace(src, path)
    return path


def write_pairs(rows, dest, count):
    written = 0
    for index, row in enumerate(rows):
        text = row["transcription"].strip()
        if not (re.search("[一-鿿]", text) and re.search("[a-zA-Z]", text)):
            continue
        audio = row["audio"]["bytes"]
        if audio and audio.startswith(b"RIFF") and audio[8:12] == b"WAVE":
            ext = ".wav"
        elif audio and audio.startswith(b"fLaC"):
            ext = ".flac"
        else:
            raise ValueError(f"unsupported audio at test row {index}")
        stem = dest / f"ascend-{index:05d}"
        stem.with_suffix(ext).write_bytes(audio)
        stem.with_suffix(".txt").write_text(text, encoding="utf-8")
        written += 1
        if written == count:
            return
    raise ValueError(f"found only {written} matching utterances")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, required=True, help="same --root as asrbench")
    parser.add_argument("--count", type=int, default=20)
    args = parser.parse_args()
    if args.count < 1:
        parser.error("--count must be positive")
    try:
        import pyarrow.parquet as pq
    except ImportError:
        parser.error("install the optional pyarrow package to read ASCEND")
    parent = args.root / "data" / "zh-en"
    parent.mkdir(parents=True, exist_ok=True)
    dest = parent / "ascend"
    if dest.exists():
        parser.error(f"{dest} exists; choose another root or move this sample set first")
    source = parquet(args.root / "cache")
    with tempfile.TemporaryDirectory(dir=args.root) as tmp:
        stage = Path(tmp) / "ascend"
        stage.mkdir()
        rows = (row for batch in pq.ParquetFile(source).iter_batches(
            batch_size=32, columns=["audio", "transcription"]
        ) for row in batch.to_pylist())
        write_pairs(rows, stage, args.count)
        (stage / "SOURCE.txt").write_text(
            f"CAiRE ASCEND, CC BY-SA 4.0, mixed-script test subset\n{URL}\n{SHA}\n",
            encoding="utf-8",
        )
        stage.rename(dest)
    print(dest)


if __name__ == "__main__":
    main()
