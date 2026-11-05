# Qualification réelle bornée : Sirat, 4 novembre 2026

Source privée de qualification : extrait 62–146 s d'une conférence Sirat,
84,022 s décodées, H.264 1080p et AAC ; SHA256
`04dc19fdbdaf1c21e525e3f014583fb3654693e37866630bd67d9048a5253ce4`.
Seize segments traduits, recalés, proviennent du snapshot local non modifié.
Le courtier de qualification a reçu deux prises avec la voix 4482, en série,
sans appel IA distant. Les deux JSON Whisper, WAV, manifestes, identifiants et
empreintes restent sous `web/.cache/dubbing-real-conference-20261104/`.

| Prise | Source | Caractères | Voix | Synthèse | Alignement | Tokens attendus = alignés |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| 01 | 0,340–39,960 s | 579 | 35,680 s | 222,39 s | 24,15 s | 103/103 |
| 02 | 40,780–83,540 s | 548 | 30,480 s | 189,32 s | 24,13 s | 90/90 |

Durées mesurées du point de vue du client, incluant le courtier. La comparaison
lexicale de l'alignement sur texte connu ne prouve pas que la voix prononce
correctement les mots. Le premier mot aligné commence à 0 s ; la justesse de
ses frontières, la fluidité, le mix et l'intelligibilité restent à écouter.
Ces deux regroupements de texte sont propres à cet essai de courtier ; ils ne
prouvent pas l'exécution du planificateur de paragraphes du worker web.

Trente échantillons globaux espacés d'environ 15 s : charge moyenne 1 min
maximale 6,37, mémoire système disponible minimale 4 380 984 Kio, espace
principal minimal 10 734 702 592 octets, annexe minimale 32 276 217 856 octets.
Ces valeurs échantillonnées ne sont pas des pics CPU/RAM des conteneurs ni une
preuve d'absence d'impact sur les autres services. Un processus `llama-tts`
a été observé à environ 4 300 212 Kio RSS ; ce relevé ponctuel ne constitue pas
un pic et peut inclure de la mémoire partagée. Les temps ne sont pas une
garantie pour d'autres conférences.

Le montage du MP4, la synchronisation S1 et les transitions de cet extrait
ne sont pas encore testés ; les anciennes qualifications de rendu court et du
pod synthétique restent distinctes. Au moment de l'essai, l'administrateur a
demandé de suspendre compilations et gros artefacts sur le disque principal.
Un scénario applicatif reprenant les prises sans duplication, un volume de
sortie borné et la disponibilité du PV RO restent nécessaires avant de lancer
le rendu et sa mesure ; ne pas utiliser l'espace de qualification audio comme
stockage de checkpoint durable ou de MP4. Production inchangée.

## Prises correspondant au découpage du worker

Le worker regroupe en réalité les 16 segments en deux paragraphes :
0,340–47,940 s (9 segments) et 49,400–83,540 s (7 segments). Les deux prises
ci-dessus n'ont pas les mêmes textes et ne peuvent pas être réutilisées comme
checkpoints du worker. Deux autres prises ont donc été synthétisées sans appel
IA distant : 35,28 s en 213,44 s (alignement 24,12 s), puis 25,36 s en
156,29 s (alignement 18,14 s). Le test Go vérifie que les empreintes de leurs
textes correspondent exactement aux paragraphes du worker, ainsi que leurs
manifestes vocaux, empreintes WAV et alignements. Les modèles ne seront pas
relancés par le scénario de montage.

Sur 29 échantillons système pendant ces deux nouvelles prises : charge sur
une minute maximale 3,82, mémoire disponible minimale 4 177 204 Kio, espace
principal minimal 10 888 146 944 octets et annexe minimale 30 148 349 952
octets. Ces mesures ne sont pas des pics des conteneurs. L'espace de
compilation sur l'annexe était monté et vérifié avant son utilisation.

Deux rendus de contrôle antérieurs, avec l'ancien regroupement des prises,
ont été produits sous `web/.cache/tts-final-qualification/results/take-01` et
`take-02`, en 640 pixels de large, décodés et sous-titrés par S1. Le second accélère la vidéo jusqu'à
1,326× ; il faut écouter et regarder pour juger du confort. Ces vidéos ne
valident pas le chemin du worker et se trouvent sur un espace temporaire.

## Essai applicatif réel à exécuter en pod isolé

Image locale `tarjama-dubbing-tests:real-conference-retained-db-20261104`,
ID `sha256:0a24f20ed83a36e47f802dd9dcaee162793860a233611c720222c7207e2cd4d4`
(ID local, pas digest de registre). Les tests de regroupement et de contrôle
des fichiers passent hors réseau. Le vrai montage n'est pas encore exécuté.

Commande : `/test -test.run=^TestRealConferenceWorkerLive$ -test.count=1 -test.timeout=30m -test.v`.
Variables : `TARJAMA_REAL_WORKER_LIVE=1`, `TARJAMA_REAL_FIXTURE=/fixture`,
`TARJAMA_REAL_JOURNAL=/journal`, `TARJAMA_REAL_OUTPUT=/output`,
`SUBTITLE_LAYOUT_SCRIPT=/layout/main.py`, `TEST_DATABASE_URL` fourni par secret
isolé et adressant PostgreSQL uniquement en loopback. Ne pas transmettre de
secret dans les arguments ou journaux.

Pod restricted UID/GID 10001, racine RO, 2 CPU/1 Gio maximum, sans capacités,
`/tmp` borné, mTLS de qualification et relais limité, PV de livraison privé RO
sur `/delivery`. Le pin source doit voir le fichier administrateur déjà copié
`sirat-62-146-qualification.mp4` ; la source n'est jamais montée directement
par l'application. Prévoir `/journal` durable privé, ainsi qu'un volume
PostgreSQL de test conservé sur échec : le test garde son schéma en cas d'erreur.
Monter un sous-répertoire dédié de `tts-final-qualification/results` en écriture
sur `/output`, avec autorisation UID 10001 ciblée sans changer les permissions
générales. Le test refuse un MP4 de plus de 512 Mio ; le courtier garde ses
réservations et plafonds existants. Après succès, préserver le MP4 et le
manifeste dans le journal pour l'examen ; après erreur conserver journal, base,
pin et diagnostics avant toute opération supplémentaire.

Créer une fixture privée RO `/fixture` contenant uniquement `segments.json`
et, sous chacun de `worker-take-01` et `worker-take-02`, `state.json`,
`4482-qwen-audio.wav`, `4482-qwen-manifest.json` et
`4482-whisper-alignment.json`, copiés depuis
`web/.cache/dubbing-real-conference-20261104/`. Vérifier les SHA256 avant et
après copie. Ne pas inclure de secrets ni les projets utilisateurs. Les
fichiers contiennent des textes et audio privés : pas de publication de
l'image ni du volume. Le test reconstruit un projet en base isolée, valide les
empreintes et les checkpoints, exécute source/VAD/TAR/VAD voix/S1/rendu,
simule l'interruption après commit avant ACK, reprend l'ACK et vérifie le MP4.
Ce scénario n'a pas encore été exécuté ; les mesures de débit, audio et
synchronisation sur cette source restent à recueillir après le passage du pod.

### Incident de cadence du premier pod

L'administrateur a conservé le résultat source-window sans ACK : le reçu
`source-info.json` porte la cadence `24168000/1008263`, rejetée par l'ancienne
limite applicative de six chiffres par composante. Les autres champs de
fenêtre annoncés sont conformes. Le correctif garde la fraction exacte et
borne les composantes positives à l'entier signé 32 bits, avec cadence entre
1 et 60 i/s ; il ne remplace pas la fraction par 24 i/s. Tests hors réseau :
métadonnées réelles, manifeste, plan sur deux heures, bornes invalides et
rendu FFmpeg court avec cette fraction. Ils ne prouvent pas le parcours pod.

Nouvelle image locale de test : `tarjama-dubbing-tests:real-conference-fps-20261104`,
ID `sha256:e6e6c8aabffb2f6959cd5557d0b4380a232ff2a0e46951a847423a91b8517211`
(ID local, pas digest de registre). Le pod, le pin, le schéma et le résultat
du premier essai restent conservés ; ne pas ACK, nettoyer ou relancer avant
instruction de l'administrateur. La reprise exacte du même job reste à vérifier.

Reçu administrateur conservé : opération source-window
`09934e423d532a9581e6d67a13891a8f`, clé
`source-1c8912f53060da495fc31320ee89b53af27b1b194df87e92cca0f4861a1fc6f3`,
état `succeeded` ; pin `e43b6662a75b542d22fe0fb6118eca26` à l'état
`committed`. La source fait 26 159 673 octets, SHA256
`04dc19fdbdaf1c21e525e3f014583fb3654693e37866630bd67d9048a5253ce4`.
Manifeste d'entrée : 194 octets, SHA256
`7ac9fd1cc25ac4ff9563a798de5a637851cf9c247fa9a0ec8b5f691b77cdc56f` ;
`source-info.json` : 174 octets, SHA256
`f83559805bfc3841d77e24eafc279ae696ea461b3621b1a838bb1e09c8ffeb54` ;
`source.flac` : 44 936 octets, SHA256
`df3593d19ac6acfe669b4972fa0df989fc32bbb94d483b491b6278a55943ad0c`.
SHA256 du journal de pin :
`4f7511f4e84986805376ff23bf37910b1e5909c23a112262cfa1ca7f25737e65`.
Le journal privé et le schéma sont conservés par l'administrateur.

### Rejeu réel réussi et inspection disponible

L'administrateur rapporte `PASS_RESTRICTED_REAL_CONFERENCE_POD` en 75,97 s
pour l'image corrigée : MP4 7 733 377 octets, SHA256
`372febc0b56e79ef7ba9c3c2d1551670ce183128d9dd4b920902c9bf83d532aa`,
67,167471 s, 1920×1080 H.264 et AAC, cadence `24168000/1008263` ; décodage
intégral vidéo et audio réussi. La copie privée de revue locale a été
revérifiée au SHA. Les 75,97 s concernent le montage et la publication du pod
avec prises préexistantes ; ils n'incluent pas la synthèse ni l'alignement.
Le scénario recharge des sorties de modèle générées auparavant et validées ;
il ne démontre pas le lancement des modèles par le worker dans ce même pod.

Inspection de neuf images réparties dans le résultat : les sous-titres sont
visibles sur fond noir, dans l'image et en deux lignes au maximum sur ces
échantillons. Cette inspection ne vérifie ni toutes les phrases ni leur
synchronisation. Le signal audio décodé a un niveau moyen de -24,1 dB et un
maximum de -4,1 dB ; un silence sous -55 dB d'environ 1,49 s apparaît vers
39,3–40,8 s. Cela ne prouve ni écrêtage perceptible absent, ni intelligibilité,
ni qualité du mix ; une écoute humaine, notamment au raccord, reste nécessaire.
L'extrait source dure 84,022 s et le résultat 67,167 s, soit un rapport global
de durée d'environ 1,25 ; ce n'est pas la vitesse de chaque portion. Le plan
exact et la mesure des vitesses locales restent à examiner lorsqu'ils seront
accessibles. L'essai ne valide pas une conférence de deux heures, le crash du
nœud ni le comportement d'une cadence variable sur une longue durée.

Les timestamps de 1 608 images décodées sont strictement croissants, avec un
pas de 41,718 à 41,719 ms sur cet extrait. `ffprobe` indique un début de piste
audio à 0 s et de piste vidéo à 0,083438 s ; sur la source copiée, les deux
commencent à 0 s. Ce décalage de métadonnées d'environ 83 ms doit être
investigué et évalué à l'écoute avant de conclure sur la synchronisation ; ces
chiffres ne prouvent pas à eux seuls qu'un décalage est perceptible en lecture.
Une comparaison de signal sur des extraits de 0,5 s situés à 5 et 15 s de
chaque prise retrouve ces échantillons dans le MP4 respectivement vers
8,710/18,709 s et 46,005/56,005 s. L'écart entre échantillons est donc de
9,999 s et 10,000 s : sur ces points, la voix a conservé sa vitesse naturelle.
Il s'agit d'un rapprochement de signal sous AAC et fond original, non d'une
vérification auditive de tous les mots ni de la synchronisation labiale.
Un essai local borné de 3 s sur la même source et le même format MP4 fragmenté
reproduit le début vidéo à 0,083417 s avec les réglages x264 usuels. Avec
`-bf 0`, les deux pistes commencent à 0 s ; `negative_cts_offsets` seul ne
supprime pas ce décalage dans cet essai. Cela oriente vers l'interaction des
images B et du muxage, sans prouver le comportement de tous les lecteurs ni
qualifier un changement de réglage, de qualité ou de performance.


## Rejeu de synchronisation, 5 novembre 2026

Résultat transmis par l'administrateur : pod restreint PASS sur une nouvelle
session Sirat avec l'image de synchronisation identifiée par le préfixe
`sha256:67147e7…`, dans le seul courtier privé. Le MP4 contient 1 608 images ;
le décodage intégral des deux pistes a réussi. Les deux pistes commencent à
`0,000000 s`, contre `0,083438 s` pour le début vidéo du rendu précédent.
Le fichier résultant dure 67,105366 s et mesure 9 017 785 octets, SHA256
`d1892198fcd4b0a88d1908714d54911529064a12503bb3c83edf9fa73375beb4`.
L'ancien MP4 a été conservé. Ce constat qualifie le début des pistes de ce
rendu ; il ne prouve pas l'absence de dérive ou la qualité perceptive sur
toute la conférence. Le résultat privé n'est pas lisible par le compte de
l'agent applicatif : ces mesures et ce SHA sont rapportés par l'administrateur,
sans revérification indépendante ici. Le digest complet de l'image du courtier
et son rapport avec l'image locale candidate restent à consigner.

L'écoute du raccord où une pause a été mesurée, la vérification de la
synchronisation en milieu et fin et la qualification longue restent ouvertes.
Le parcours utilisait des prises préexistantes et ne qualifie pas à lui seul
le lancement des modèles par la commande worker de release.
