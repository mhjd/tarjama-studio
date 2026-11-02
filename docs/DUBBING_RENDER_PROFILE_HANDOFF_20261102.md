# Proposition administrateur : profil isolé de rendu S1 d'une unité

Cette candidate est destinée à la **qualification hors production**, sans activation. Le point d'entrée est `web/dubbing/render_profile.py`, appelé avec un seul paramètre `voice_id` strictement parmi `4482`, `1770`, `6318` ; ses chemins sont fixés à `/inputs` et `/outputs`. Aucune entrée ne contient de chemin, de commande, de filtre FFmpeg, d'ASS ou d'URL. Le profil, son image et ses quotas ne sont pas encore installés.

## Entrées fixées

Quatre fichiers réguliers distincts, montés en lecture seule, pas de lien symbolique :

| Nom | Maximum | Contenu |
| --- | ---: | --- |
| `source.mp4` | 8 Mio | Unité source préalablement découpée et normalisée : H.264 640×360 à 24/1 i/s, une piste AAC, aucune autre piste, durée positive ≤ 60 s. |
| `audio.wav` | 8 Mio | Une prise française naturelle, PCM signé 16 bits mono 24 kHz, durée positive ≤ 90 s. |
| `alignment.json` | 1 Mio | Objet contenant `words`, liste non vide d'objets `{"word":"...","start":0.0,"end":0.5}` ; secondes relatives au début de la prise, bornes finies et départs monotones. Les champs supplémentaires renvoyés par Whisper sont tolérés. |
| `manifest.json` | 64 Kio | UTF-8 JSON suivant le schéma ci-dessous. |

Exemple de structure, tailles et empreintes illustratives seulement :

```json
{"version":1,"source_ms":1000,"voice_seconds":0.8,
 "inputs":{"source.mp4":{"size":123,"sha256":"<64 hex minuscules>"},
           "audio.wav":{"size":123,"sha256":"<64 hex minuscules>"},
           "alignment.json":{"size":123,"sha256":"<64 hex minuscules>"}},
 "segments":[{"id":"segment-1","start_ms":0,"end_ms":1000,"french":"Bonjour."}]}
```

`version` est l'entier 1 ; `source_ms` et les bornes sont des entiers en millisecondes relatives au début de `source.mp4`. `voice_seconds` est un nombre fini. Les segments, 1 à 1 000, sont ordonnés, positifs, sans chevauchement, contenus dans la source ; identifiants uniques `[A-Za-z0-9_-]{1,128}`. Le texte français est non vide et alignable. Les champs supplémentaires du manifeste et des segments sont refusés. Les tailles et SHA256 des trois fichiers sont recalculés ; la couverture lexicale de l'alignement doit correspondre exactement au texte connu, après la normalisation utilisée par `alignment.py`. Les durées déclarées sont comparées à `ffprobe` (tolérance 150 ms) et au WAV (10 ms). Un contrôle de décodage complet de la **source** et une pré-réservation fiable des temporaires restent à intégrer/qualifier dans le profil administré.

Une unité correspond actuellement à un paragraphe vocal et à son extrait source complet, y compris les silences ; les frontières avec les autres unités doivent être décidées par le worker. Cette candidate ne résout pas l'assemblage des intervalles et silences entre paragraphes sur une longue vidéo. Les durées vocales étant variables, un écart important entre texte et source peut entraîner une vitesse vidéo déraisonnable : ce cas doit être détecté au niveau métier avant activation ; aucun seuil de vitesse n'est imposé ici.

## Sorties

- `result.mp4` : H.264/AAC avec français à vitesse naturelle, original recalé et atténué et sous-titres français S1 incrustés, strictement moins de 16 Mio ; décodage complet vérifié. Les attributions de la référence sont dans les métadonnées.
- `result.json` : JSON UTF-8 au plus 64 Kio, objet `{"version":1,"size":N,"sha256":"...","duration_ms":N,"voice_id":"4482","segments":[{"id":"...","start_ms":N,"end_ms":N}]}`. Les temps sont relatifs à l'unité rendue ; les IDs sont conservés. Ce fichier contient des identifiants de segments privés, à traiter comme donnée utilisateur.
- `stdout` : prévoir au plus 1 Mio côté courtier ; aucune donnée personnelle ne doit y être écrite. En cas d'erreur, le point d'entrée CLI émet uniquement `Rendu isolé impossible` sur stderr et retourne un code non nul.

Les deux sorties ne constituent pas une transaction atomique en cas d'arrêt brutal ; tout résultat d'un conteneur échoué doit être ignoré et son espace nettoyé par le courtier. Le worker doit vérifier les empreintes, le bail et la version avant publication puis ACK. L'admission doit réserver **avant écriture** entrées, sorties et espace de travail ; les contrôles de taille après FFmpeg ne sont pas un quota physique. Les maxima de transfert sont 8+8+1+1/16 Mio d'entrées et 16+1/16+1 Mio de sorties, soit 34 Mio + 128 Kio ; cela exclut les temporaires et ne garantit pas la capacité sous 64 Mio de réservation globale si d'autres opérations sont admises.

## Dépendances testées et construction

Image média de base déjà présente pour l'essai, **pas une image finale du profil** : `sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`, Python 3.11.2, FFmpeg 5.1.9-0+deb12u1 avec libass 0.17.1 et fontconfig 2.14.1 ; `fc-match Arial` renvoie Noto Sans Regular dans cette image. Conserver les polices et la configuration de substitution pour que la mesure S1 corresponde à l'incrustation. Le VAD testé est `webrtcvad_wheels` 2.0.14.post1, roue SHA256 `f20b5a3c9c206ab8572120a61cd5d175a65e059bd2e4cd2de28db4c17c5269dd` ; l'extension installée testée a SHA256 `5b57e9ddc5c35f36b021f7bf7e6f5d866ae0470e3334f8bc3a4ff34d802ffede`.

Installer à chemins fixes : les modules `web/dubbing/{render_profile,render_contract,alignment,media,runtime,speech,timing}.py`, le binaire construit depuis `web/backend/cmd/dubbing-s1` en `/app/bin/dubbing-s1`, et les trois fichiers `web/backend/internal/subtitlelayout/{main,layout,candidate}.py` en `/app/subtitlelayout/`. Le binaire Go local utilisé pour l'essai a SHA256 `2cf3e391454880b0135b68dfa0eca3b3c147f9300e2ba9d7d9e233cdf38d3563` ; reconstruire depuis le commit de livraison et épingler son empreinte et celle de l'image finale. Le moteur S1 requiert libass via ctypes ; Pillow n'est pas requis. L'adaptateur S1 valide un champ arabe non vide même en rendu français : le profil lui fournit localement `—` comme valeur technique, jamais affichée ni enregistrée dans le résultat.

L'image finale doit être construite et inspectée par l'administrateur ; réseau coupé, utilisateur non privilégié, racine et entrées en lecture seule, pas de secrets montés, interdiction de nouveaux privilèges, PID, CPU, mémoire, temps et stockage bornés. Il faut un cache fontconfig accessible en écriture dans un espace temporaire privé et tenir compte du fait que le tmpfs est compté dans la mémoire. Prévoir interruption du groupe de processus et nettoyage même après crash ; ne pas modifier les protections actives.

## Essais et limites

La prise réelle `names` déjà qualifiée (17,38 s source, 14,72 s voix) a été rendue hors réseau en conteneur 2 CPU/1 Gio, avec le véritable binaire S1 et WebRTC VAD : durée obtenue 18,458 s, 9 segments alignés, MP4 intégralement décodé, SHA256 `1b68cdce79efa91d6c5e5978978a8fafb46b061bb57d22e256b9e76f43995892`. Les données source privées ne sont pas dans Git. Tests de refus dans `test_render_profile.py` ; suite Python hors réseau : 23 tests réussis dans l'image média, dont FFmpeg et assemblage. Le test réel a utilisé des montages locaux distincts ; il ne qualifie pas une image finale ni un profil courtier.

Avant qualification administrée : mesurer RSS et temporaires sur plusieurs cas, taille maximale, disque plein simulé, interruption/timeout, incohérences et remplacement concurrent ; vérifier refus avant écriture et nettoyage. Tester le chemin mTLS et les refus depuis un worker isolé. Les bornes sont provisoires, non une garantie pour les longues vidéos. Aucun déploiement ni activation n'est autorisé par cette passation.
