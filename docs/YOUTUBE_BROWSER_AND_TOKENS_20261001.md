# Enquête navigateur et jetons YouTube — 1 octobre 2026

## Conclusion

La piste prioritaire est un fournisseur automatique de PO Tokens utilisé par
yt-dlp, avant un téléchargeur Chromium fait maison. C'est une recommandation
d'essai, pas une correction validée de l'incident. Un token absent peut produire
un403 média, mais les diagnostics actuels ne prouvent pas cette cause.

Références primaires consultées :
- https://github.com/yt-dlp/yt-dlp/wiki/PO-Token-Guide
- https://github.com/yt-dlp/yt-dlp#dependencies
- https://github.com/Brainicism/bgutil-ytdlp-pot-provider
- https://github.com/coletdjnz/yt-dlp-getpot-wpc
- https://github.com/LuanRT/BgUtils

Le guide yt-dlp recommande mweb avec un fournisseur de tokens GVS et cite BgUtils,
puis WPC comme alternative. L'avertissement BgUtils précise qu'un token ne garantit
pas de supprimer les403 ou les vérifications anti-robot. Ces outils restent
tributaires des évolutions YouTube.

## Sources inspectées et faits locaux

Preuves locales : `web/.cache/youtube-browser-research-20261001/`.

BgUtils provider2.0.0 : tag vérifié, commit
`37169ee2656e08c5c2e5dc9df4c598c0cb4c88a8`, archive source SHA256
`aa92bac728aebe2d3dbf2081b27523da95ef0fbc6a97540b44b398ba5383ccc6`.
Le lockfile référence bgutils-js4.0.3 ; intégrité SHA512 de son archive vérifiée.

WPC inspecté au commit `c75bca75ae94b07908ce62303eafeeb45bcbcec1`.
Ces clones sont des sources d'enquête, pas des dépendances installées en production.

| Approche | Fonction | Conclusion pour Tarjama |
|---|---|---|
| curl_cffi | Empreinte réseau de navigateur sans DOM ni Chromium | Peut se tester séparément ; n'est pas équivalent à obtenir les tokens attendus |
| BgUtils | Attestation et création de tokens, environnement JS simulé | Premier candidat : pas besoin de Chromium ; Node22 déjà présent |
| WPC | Lance Chromium et utilise WebPoClient pour produire les tokens | Alternative expérimentale, qualification supplémentaire nécessaire |
| Téléchargeur Playwright maison | Navigation et extraction de flux propres | Non retenu en premier : dupliquerait des fonctions existantes et leur maintenance |

Dans BgUtils, `getpot_bgutil_script.py` transmet `request.request_proxy` au script
avec `-p` ; le transport axios utilise explicitement cet agent et `proxy:false`.
Le mode script permet une génération dans le même conteneur isolé, sans nouveau
serveur partagé. Son surcoût est un processus Node par génération et son cache
concurrent est déconseillé upstream. Un cache éphémère propre à l'opération
éviterait le partage entre jobs. Pas de HOME détourné : XDG_CACHE_HOME configurable.

WPC utilise nodriver, `headless=False`, passe `--proxy-server` et lance YouTube.
Il nécessite Chromium et un environnement graphique ; compatibilité rootfs,
mémoire, sandbox navigateur et protections réseau à qualifier. Ne pas résoudre
un échec de sandbox en désactivant celle-ci ou en privilégiant le conteneur.

Notre nightly2026.09.27.232945 utilise par défaut visionos/web d'après son code.
Le profil actuel n'installe aucun fournisseur PO Token et ne fixe pas de client.
Le simple ajout de Node pour EJS résout les défis JS de yt-dlp, mais n'installe
pas un fournisseur PO Token. Le filtre de formats impose HTTPS ; les formats
HLS de web_safari ne seraient pas sélectionnés par ce contrat actuel. Changer
simultanément client, formats, IP et dépendances rendrait la comparaison ambiguë.

## Prérequis réseau établi par inspection

`AllowedVideoHost` permet youtube.com, googlevideo.com, ytimg.com et
youtubei.googleapis.com. Il ne permet ni jnn-pa.googleapis.com ni gstatic.com.

BgUtils provider appelle `buildURL("GenerateIT")` sans deuxième argument.
Dans la dépendance exacte bgutils-js4.0.3, cela donne le domaine
`jnn-pa.googleapis.com`. Cette destination est donc refusée par notre politique.
Le script BotGuard est aussi téléchargé depuis une URL fournie par la réponse
d'attestation ; ses domaines réellement nécessaires restent à observer sous
contrôle administrateur. Ne pas inventer une liste large d'autorisations.

La bibliothèque propose une variante d'endpoint youtube.com/api/jnn/v1 via le
deuxième argument de buildURL, mais le provider inspecté ne la sélectionne pas.
Pas de patch opportuniste du provider pour cacher ce prérequis dans cet essai.

Le diagnostic Python existant n'observe pas les appels réseau du processus Node
ou de Chromium. Une trace HTTP Python vide ne prouverait pas leur absence.
Leur observation doit passer par la capture administrée, avec champs filtrés,
sans afficher les tokens, URL signées, cookies, réponses ou corps BotGuard.

## Essai à préparer avec l'administrateur

Ne pas déployer ou construire une grosse candidate Chromium avant cette revue.
L'essai autre vidéo nightly préparé séparément reste distinct de cette stratégie.

1. Revoir le mode script BgUtils2.0.0 dans l'opération isolée existante et la
   génération éphémère par opération ; proposer un profil candidat sans activation
   permanente. Aucun service public de génération de tokens.
2. Revoir le besoin exact jnn-pa.googleapis.com:443 et les domaines du script
   d'attestation. Si une extension est approuvée, la limiter au téléchargement
   candidat, avec DNS/publicIP pinning, TLS, WARP et absence de repli direct.
   Si elle n'est pas possible, rapporter ce blocage ; aucune ouverture globale Google.
3. Préparer avec Tarjama une image épinglée (nightly exacte et provider2.0.0),
   vérifier chargement/disponibilité du plugin et transmission du proxy hors réseau.
   Configurer explicitement mweb selon le guide, limiter le provider au mode script.
   Éviter les logs verbose/trace réels qui peuvent exposer tokens et content-binding.
4. Un seul essai vidéo hors métier sur b1MKJ5gHig0 : pas de cookies personnels,
   compte YouTube, appel IA, export, modification de projet, essai Sirat ou boucle.
   Attester par signaux booléens seulement que le provider a été invoqué et qu'un
   token non vide a été fourni, sans sa valeur. Rapporter temps, résultat et capture.
5. Préserver preuves avant ACK, vérifier le média si disponible, puis restaurer
   les profils/politiques d'origine. Un succès unique ne qualifie pas la durabilité.

## État

Enquête documentaire et inspection de code terminées ; archive dépendance
vérifiée. Aucun token réel généré, téléchargement ou navigateur réseau lancé.
Aucune image BgUtils/Chromium construite/importée, protection ou production modifiée.
Le prérequis réseau explique pourquoi un essai immédiat inchangé serait incomplet.

## Prompt administrateur

Lis `/home/codex/projects/tarjama-studio/docs/YOUTUBE_BROWSER_AND_TOKENS_20261001.md`.
Le propriétaire autorise l'enquête sur les jetons/navigateurs. Le candidat prioritaire
est BgUtils2.0.0 en mode script dans l'opération download isolée, avec la nightly
déjà testée et mweb. Le code révèle un accès à jnn-pa.googleapis.com actuellement
refusé, plus une URL d'interpréteur dynamique à examiner. Revois les prérequis
et précise le contrat candidat autorisable ; ne lance pas encore de téléchargement
et n'élargis pas les protections globales. Tarjama préparera l'image et les tests
hors réseau une fois ce contrat établi. L'essai éventuel sera unique sur la vidéo
France24, sans cookies personnels, IA ou données utilisateur.
