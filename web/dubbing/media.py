"""Offline media assembly adapted from 3a57a42, never changes a source project.

Called only inside the future isolated media profile. Input media belongs to
one job. CPU, RAM and temporary disk must also be bounded by its administrator.
"""
from pathlib import Path
from fractions import Fraction
import wave
from timing import RATE, Paragraph, CLIError, atempo, timeline, voice_slot
from speech import introductions, duck_windows
from runtime import bounded_run

def run(command, *, cwd=None):
    return bounded_run(command,cwd=cwd or Path.cwd(),timeout=900)

def atomic_write(path,data):
    temporary=path.with_suffix(path.suffix+'.partial')
    temporary.write_bytes(data)
    temporary.replace(path)

def render_piece(video, piece, fps_text, directory, index):
    frames = piece["frames"]
    seconds = frames / float(Fraction(fps_text))
    samples = round(seconds * RATE)
    graph = (
        f"[0:v:0]setpts=(PTS-STARTPTS)/{piece['source_speed']:.12g},fps={fps_text},"
        f"tpad=stop_mode=clone:stop_duration=1,trim=end_frame={frames},setpts=N/({fps_text}*TB)[v];"
        f"[0:a:0]asetpts=PTS-STARTPTS,aresample={RATE},{atempo(piece['source_speed'])},"
        f"apad=whole_len={samples},atrim=end_sample={samples},asetpts=PTS-STARTPTS[a]"
    )
    name = f"piece-{index:04d}.mkv"
    run(["ffmpeg", "-nostdin", "-v", "error", "-ss", str(piece["source_start_ms"] / 1000),
         "-t", str((piece["source_end_ms"] - piece["source_start_ms"]) / 1000), "-i", str(video),
         "-filter_complex_threads", "1", "-filter_complex", graph, "-map", "[v]", "-map", "[a]", "-c:v", "libx264", "-preset", "fast",
         "-crf", "18", "-pix_fmt", "yuv420p", "-bf", "0", "-threads", "2", "-c:a", "flac", name], cwd=directory)
    return name


def concatenate_pieces(directory, pieces, fps_text):
    # Matroska's rounded per-file durations can accumulate gaps. Set exact
    # frame-grid durations so picture/background stay on the mapped timeline.
    fps = float(Fraction(fps_text))
    listing = "".join(f"file 'piece-{i:04d}.mkv'\nduration {piece['frames'] / fps:.12f}\n"
                      for i, piece in enumerate(pieces))
    atomic_write(directory / "pieces.txt", listing.encode())
    run(["ffmpeg", "-nostdin", "-v", "error", "-y", "-f", "concat", "-safe", "1", "-i", "pieces.txt",
         "-c", "copy", "retimed-source.partial.mkv"], cwd=directory)
    (directory / "retimed-source.partial.mkv").replace(directory / "retimed-source.mkv")


def silence(handle, frames: int) -> None:
    if frames < 0:
        raise CLIError("La piste vocale dépasse la durée de la vidéo")
    while frames:
        count = min(frames, RATE * 10)
        handle.writeframesraw(b"\0\0" * count)
        frames -= count


def assemble_voice(groups: list[Paragraph], directory: Path, duration_ms: int, output: Path) -> None:
    with wave.open(str(output), "wb") as target:
        target.setparams((1, 2, RATE, 0, "NONE", "not compressed"))
        cursor = 0
        for index, paragraph in enumerate(groups):
            start, end = voice_slot(paragraph)
            start_frame, end_frame = round(start * RATE / 1000), round(end * RATE / 1000)
            if start_frame < cursor:
                raise CLIError("Paragraphes audio qui se chevauchent")
            silence(target, start_frame - cursor)
            with wave.open(str(directory / f"{index:04d}-fitted.wav"), "rb") as chunk:
                if (chunk.getnchannels(), chunk.getsampwidth(), chunk.getframerate(), chunk.getnframes()) != (1, 2, RATE, end_frame - start_frame):
                    raise CLIError("Morceau audio non aligné à l'échantillon")
                while data := chunk.readframes(RATE * 10):
                    target.writeframesraw(data)
            cursor = end_frame
        silence(target, round(duration_ms * RATE / 1000) - cursor)


def duck_windows_expression(windows, bed_db, *, attack=.35, release=1.0):
    gain = 10 ** (bed_db / 20)
    envelopes = []
    for window in windows:
        a, b = (v / 1000 for v in window)
        # Hold through all pauses inside a paragraph: avoid pumping every word.
        envelopes.append(f"max(0,min(1,min((t-{a - attack:.3f})/{attack:.3f},({b + release:.3f}-t)/{release:.3f})))")
    # FFmpeg parses a+b+c as a left-deep tree and hits its recursion limit on
    # long videos. A balanced sum keeps the same envelope with logarithmic depth.
    while len(envelopes) > 1:
        envelopes = [f"({envelopes[i]}+{envelopes[i + 1]})" if i + 1 < len(envelopes) else envelopes[i]
                     for i in range(0, len(envelopes), 2)]
    return f"1-{1 - gain:.9f}*min(1,({envelopes[0] if envelopes else '0'}))"


def render_natural_documentary(source, raw_takes, groups, natural_seconds,
                               source_ms, fps, source_speech, french_speech,
                               directory):
    """Prepare retimed picture/original and unretimed French, not final captions.

    Known-text word alignment is a separate per-take unit. The trusted caller
    remaps its short S1 captions using the returned placements before final_mux.
    This function must receive a fresh, private job directory.
    """
    directory=Path(directory)
    if directory.exists() or len(raw_takes)!=len(groups):
        raise CLIError("Un nouveau dossier et toutes les prises sont requis")
    directory.mkdir(mode=0o700)
    intro,cues=introductions(groups,source_speech)
    pieces,mapped,duration=timeline(groups,natural_seconds,source_ms,float(Fraction(fps)),intro_ends=intro)
    for index,(take,placement) in enumerate(zip(raw_takes,mapped)):
        start,end=voice_slot(placement)
        frames=round(end*RATE/1000)-round(start*RATE/1000)
        # No atempo on French. Pad only the few frame-rounding milliseconds.
        run(["ffmpeg","-nostdin","-v","error","-i",str(take),"-af",
             f"loudnorm=I=-20:TP=-3:LRA=7,aresample={RATE},apad=whole_len={frames},atrim=end_sample={frames}",
             "-ar",str(RATE),"-ac","1","-c:a","pcm_s16le",f"{index:04d}-fitted.wav"],cwd=directory)
    assemble_voice(mapped,directory,duration,directory/'voice.wav')
    for index,piece in enumerate(pieces):
        render_piece(source,piece,fps,directory,index)
    concatenate_pieces(directory,pieces,fps)
    return {"pieces":pieces,"placements":[vars(p) for p in mapped],
            "duration_ms":duration,"intro_cues":cues,
            "duck_windows":duck_windows(mapped,french_speech),"french_speed":1}


def voice_credit(voice_id):
    references={"4482":"4482_3103_000063-0001_enhanced.wav","1770":"1770_1028_000036-0002_enhanced.wav","6318":"6318_7016_000027-0002_enhanced.wav"}
    if voice_id not in references: raise CLIError("Référence vocale inconnue")
    return ("Synthetic French voice: Qwen3-TTS (Apache-2.0). Reference: CML-TTS, Oliveira et al. (2023), "
             "enhanced by Kyutai/ai-coustics; CC-BY-4.0 https://creativecommons.org/licenses/by/4.0/ ; "
             "https://huggingface.co/kyutai/tts-voices/blob/323332d33f997de8394f24a193e1a76df720e01a/cml-tts/fr/"+references[voice_id])


def final_mux(directory, windows, *, bed_db=-24, voice_id="4482"):
    """S1 ASS must already be prepared from voice-aligned cues by the Go service.

    Direct mix/mux avoids the prototype's full-size intermediate PCM mix.wav.
    The isolated profile still needs space for source, pieces, WAV and MP4.
    """
    if not -60<=bed_db<=0: raise CLIError("Niveau de fond invalide")
    directory=Path(directory)
    if not (directory/'subtitles.ass').is_file() or (directory/'dubbed.mp4').exists():
        raise CLIError("Sous-titres requis et sortie neuve attendue")
    credits = voice_credit(voice_id)
    duck=duck_windows_expression(windows,bed_db)
    graph=(f"[0:a:0]loudnorm=I=-20:TP=-3:LRA=11,aresample={RATE},asetnsamples=n=480:p=0,"
           f"volume='{duck}':eval=frame[bed];"
           "[1:a:0]aformat=channel_layouts=stereo[voice];"
           "[bed][voice]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.89:level=false:latency=true[mix]")
    (directory/'mix.ffscript').write_text(graph)
    run(["ffmpeg","-nostdin","-v","error","-i","retimed-source.mkv","-i","voice.wav",
         "-filter_complex_threads","1","-filter_complex_script","mix.ffscript",
         "-map","0:v:0","-map","[mix]","-vf","ass=subtitles.ass",
         "-c:v","libx264","-preset","fast","-crf","20","-threads","2",
         "-pix_fmt","yuv420p","-c:a","aac","-movflags","+faststart",
         "-map_metadata","-1","-metadata","comment="+credits,"dubbed.partial.mp4"],cwd=directory)
    (directory/'dubbed.partial.mp4').replace(directory/'dubbed.mp4')
