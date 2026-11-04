# Transport TAR des lots audio — étude hors production

## Mesure d'un membre sans extraction

Dans un conteneur sans réseau, racine RO, 2 CPU et 1 Gio de mémoire, un TAR
USTAR a été lu séquentiellement via `tarfile` en mode flux. Le membre régulier
`part-0000.flac` a alimenté directement `ffmpeg` par son entrée standard, par
blocs de 64 Kio ; aucun fichier membre n'a été extrait. Sur 60 s de bruit
synthétique : TAR 5 785 600 octets, membre 5 774 410 octets, PCM décodé
5 760 000 octets, identique octet pour octet à la lecture directe ; 0,136 s pour
le transfert/décodage, pic cgroup du test 45 191 168 octets. `qualify_tar_stream.py`
reproduit cette mesure avec `--tar-only`.

Cela évite une **copie sur disque**, pas toutes les copies en mémoire : Python,
les pipes noyau et FFmpeg utilisent des tampons. Cet essai lit un membre ; il
ne prouve pas encore l'enchaînement complet des lots et des silences, ni la
validité d'un TAR non fiable. Le lecteur de démonstration `tarfile` n'est pas
un parseur d'admission sûr à réutiliser tel quel.

## Taille d'une sortie de deux heures

La piste de sortie est mono, 48 kHz, 16 bits : deux heures représentent
691 200 000 octets de PCM, soit 659,18 Mio. Un essai séparé avec 2 h de bruit
blanc synthétique, encodage FLAC du même environnement (FFmpeg, mono s16), a
produit **692 040 576 octets, soit 659,98 Mio**. Le décodage complet a confirmé
345 600 000 échantillons ; encodage 15,615 s avec 2 CPU, sortie ext4 réservée à
768 Mio. La fixture a été retirée. C'est une mesure sur bruit difficile à
compresser, **pas une borne mathématique du format** ni une mesure sur des voix
réelles. Une vidéo source de 2 h peut produire une piste plus longue après
adaptation à la voix naturelle. Le plafond proposé de 768 Mio doit donc rester
un quota contrôlé : dépassement = échec propre, aucune garantie universelle.

Le pic cgroup observé de ce second test a atteint **1 073 741 824 octets**, soit
le plafond de 1 Gio, malgré la réussite. La mesure ne distingue pas ici mémoire
anonyme et cache de fichiers ; elle ne démontre pas une charge sûre pour les
autres services. La gestion du cache, la pression mémoire et la concurrence
doivent être mesurées avec le vrai transport administrateur avant adoption.

L'archive et la sortie existent en même temps. Si `parts.tar` peut atteindre
1 Gio et `voice.flac` 768 Mio, l'admission doit pouvoir réserver **1,75 Gio**
pour ces seuls deux fichiers, plus manifeste, métadonnées, marge disque et
autres travaux concurrents. Une enveloppe commune d'1 Gio ne garantit pas les
deux plafonds ; si elle est maintenue, le courtier doit refuser les combinaisons
qui ne tiennent pas avant de commencer. L'enveloppe de l'annexe de qualification
audio reste séparée des réservations du courtier.

## Contrat proposé

Le worker construit un manifeste immuable version 2 selon
`DUBBING_VARIABLE_FIFO_CONTRACT_20261104.md`, avec jusqu'à 1000 entrées et
silences explicites. `parts.tar`, borné à 1 Gio, ne contient que les membres
audio réguliers, dans l'ordre du manifeste, nommés `part-NNNN.flac` selon leur
indice, chacun de 16 Mio au plus. Un silence ne produit aucun membre. Le worker
calcule au préalable la taille et le SHA d'un TAR déterministe USTAR à partir
des lots réellement immuables, persiste l'identité et la clé d'opération, puis
le **streame directement** dans l'upload sans archive temporaire locale.
Le transport courant exigeant un SHA avant l'upload, cela implique normalement
deux lectures des lots : première passe pour le SHA TAR, seconde pour l'envoi.
Une vérification avant/après ne remplace pas une garantie d'immuabilité.

Le courtier réserve physiquement l'archive et la sortie, vérifie taille et SHA
de l'archive, puis la présente en lecture seule au producteur. Le producteur
doit lire le TAR séquentiellement **sans extraction** : décodeur FLAC par membre,
PCM passé au seul encodeur final, zéros générés pour les silences. Les pipes
entre producteur, décodeurs et encodeur doivent rester bornés et traités
concurremment pour éviter l'interblocage. Les empreintes et nombres
d'échantillons sont contrôlés par membre ; les divergences ne produisent aucun
résultat validé. Les deux FIFO de sortie, le reçu final, la vérification du
flux/décodage, l'ACK après checkpoint, le fencing, l'annulation durable et la
reprise intégrale depuis les lots suivent le contrat FIFO précédent.

L'admission TAR doit être stricte : en-têtes USTAR valides, checksum, taille,
ordre, noms et membres réguliers exclusivement ; refuser doublons, liens,
répertoires, chemins, extensions PAX/GNU, membres surnuméraires, tailles
incohérentes, troncature et fin/padding non conformes. Le nombre maximal et le
plafond agrégé doivent être vérifiés indépendamment. Tout résultat partiel reste
privé jusqu'aux vérifications du courtier et du commit PostgreSQL sous bail.

## Candidate TAR préparée

Le producteur distinct est désormais `web/dubbing/onepass_tar_fifo_profile.py`.
Image locale `tarjama-onepass-tar:qualification-20261104`, ID Docker
`sha256:95c45ea2e6b8da0a90111be0bdf2a68d6b3bf9e7e15163c2b7d054b83c117b6a`
(ID local, pas digest de registre). Entrypoint fixe
`/usr/bin/python3 -B /app/onepass-tar/onepass_tar_fifo_profile.py`.
Entrées `manifest.json` version 2 et `parts.tar` uniquement ; deux FIFO fixes
`/outputs/voice.flac`, `/outputs/result.json`, lecteur ouvert par le courtier.
Le manifeste accepte 1 à 1000 entrées dont des silences et une piste produite
de 2 h maximum ; TAR 1 Gio, membre 16 Mio, sortie 768 Mio, manifeste 256 Kio.
Le TAR exact contient pour chaque membre audio un en-tête USTAR de 512 octets,
les octets et leur padding nul jusqu'au bloc suivant, puis exactement deux blocs
terminaux nuls de 512 octets : pas de padding supplémentaire après ces blocs.
La taille est vérifiée avant lancement de l'encodage. Réserver physiquement
l'archive et la sortie séparément avant admission, et garantir l'immuabilité des
entrées ; les maxima cumulés sont 1 Gio + 768 Mio hors marges et autres jobs.

Chaque membre est décodé séquentiellement par un FFmpeg distinct et son SHA est
vérifié pendant la lecture ;
les PCM et les zéros des silences alimentent un unique encodeur FLAC, sans
extraction ni fichier audio temporaire. Le producteur peut envoyer un flux
partiel avant de constater une erreur : le courtier doit impérativement le
garder privé et le rejeter en l'absence de reçu valide et de décodage complet.
Le reçu contient la version, le SHA du manifeste, le SHA et la taille du flux
et le nombre d'échantillons attendu. Le courtier contrôle lui-même ces valeurs,
ainsi que l'identité de l'archive, avant checkpoint, publication ou ACK. Délai
global, annulation, tombes et nettoyage sont à fournir par le superviseur.

Le candidat applicatif `streamDubbingPartsTar` génère un USTAR déterministe à
partir de lots contrôlés, directement vers un `io.Writer`, sans TAR temporaire.
Il calcule taille et SHA ; une passe vers `io.Discard` puis une passe d'upload
permettent le protocole à SHA préalable, sous réserve d'entrées immuables. Ce
composant est maintenant branché au client HTTP **de qualification** ; aucun
worker public ne l'appelle. `uploadDubbingPartsTar` calcule d'abord SHA/taille,
puis produit le TAR une seconde fois directement dans le corps PUT à travers un
pipe borné. Une réponse HTTP précoce ferme le pipe et ne laisse pas de goroutine
bloquée ; les tests couvrent le refus et le contenu reçu. Les lots doivent rester
immuables pendant les deux lectures.

Essais hors réseau : Go/TAR/FIFO interopérables, sortie PCM et reçu exacts ;
archives tronquées, membre surnuméraire, doublon, ordre, chemin, lien, PAX,
nom masqué, checksum et identité modifiée refusés sans reçu ; quota réduit et
SIGKILL du producteur/encodeur sans reçu, puis reprise. L'image construite a
passé ces tests, y compris **130 vrais membres audio** sous limite de 64
descripteurs. Un essai synthétique de 2 h/132 parties, dont une seconde de voix
de test et le reste de silence, a produit 345 600 000 échantillons exacts après
SIGKILL et reprise, en 4,469 s, réservation ext4 768 Mio, pic cgroup 38 367 232
octets. Cette fixture hautement compressible ne prédit pas le coût d'une
conférence réelle ; le précédent essai de bruit a atteint la limite 1 Gio de
mémoire cgroup. Les fichiers temporaires ont été retirés.

À l'issue de ces essais locaux, le courtier de test n'avait pas encore exécuté
cette image ; voir l'actualisation ci-dessous. La concurrence, les arrêts du
nœud et le parcours long réel restent à qualifier. Aucune production n'a été
modifiée.

**Actualisation courtier et raccord applicatif :** l'administrateur a installé
le profil privé `tarjama-onepass-tar-test-v1` et qualifié 130 membres et un
silence, réservations 1 Gio/768 Mio, PCM, reçus et ACK. Le test applicatif
`TestSourceComposeVADLiveSynthetic` a ensuite utilisé PostgreSQL isolé, le vrai
courtier et le relais mTLS pour reconstruire une piste depuis les checkpoints
de composition : trois lots incluant 60 s de silence, durée 130 s, PCM intégral
vérifié et ACK perdu/repris. Le TAR est envoyé en flux sans fichier local.
Un second essai a synthétisé et aligné avec les vrais profils Qwen et Whisper,
puis construit le TAR à partir de ces checkpoints : voix 960 ms, PCM identique.
Il ne s'agit pas d'une évaluation de qualité vocale ni d'une conférence longue.

Un autre test a lancé le vrai `DubbingWorker.Once` dans un processus distinct et
l'a tué par SIGKILL **après ACK distant, avant son enregistrement local**. La
base PostgreSQL isolée est restée active ; après réconciliation et expiration
du bail de test, le résultat a été repris sans second job TAR. Il ne valide ni
SIGKILL pendant l'upload/rendu, ni perte de nœud, ni publication finale vidéo.

`prepareTarAudio` reste opt-in, non activé en production. Le cache applicatif
de ce test est volontairement limité à 16 Mio pour ne pas écrire une piste
longue sur le disque principal. Le profil courtier accepte 768 Mio, mais un
stockage durable réservé et qualifié côté application, le VAD par fenêtres, la
reprise après perte du nœud et la réconciliation d'annulation/nettoyage des
opérations TAR restent nécessaires avant un essai long complet. Les tests ne
confèrent aucune autorisation d'activer ou de déployer.
