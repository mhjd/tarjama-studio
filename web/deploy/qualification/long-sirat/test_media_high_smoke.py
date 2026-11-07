#!/usr/bin/env python3
"""Private offline one-second high-quality media smoke; no user files."""
import runpy
from pathlib import Path

source = runpy.run_path(str(Path(__file__).with_name("test_media_smoke.py")))
client = source["CLIENT"]
old_quality = '"quality":"low"'
assert client.count(old_quality) == 1
client = client.replace(old_quality, '"quality":"high"')
old_result = 'print("LOCAL_MEDIA_TINY_EXPORT_PASS",len(data))'
assert client.count(old_result) == 1
client = client.replace(old_result, '''open("/tmp/high.mp4","wb").write(data); probe=json.loads(subprocess.check_output(["ffprobe","-v","error","-show_entries","stream=codec_type,codec_name","-of","json","/tmp/high.mp4"])); kinds={x["codec_type"] for x in probe["streams"]}; assert {"video","audio"} <= kinds; subprocess.run(["ffmpeg","-v","error","-i","/tmp/high.mp4","-f","null","-"],check=True,stdout=subprocess.DEVNULL); print("LOCAL_MEDIA_HIGH_DECODE_PASS",len(data))''')
main = source["main"]
main.__globals__["CLIENT"] = client
main()
