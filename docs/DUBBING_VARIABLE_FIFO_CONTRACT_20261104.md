# Piste variable par FIFO — candidat hors production

Image locale `tarjama-onepass-variable:qualification-20261104`, ID Docker
`sha256:cc7471e0296e256e04b0a4e114ea701bfd3e5df612ad096af82e7e4097902d54`.
C'est l'ID local, pas un digest de registre ; la base locale utilisée a pour ID
`sha256:9b8806cbddc3f3418d6f982907f65b3fbe3a74de80b50fd5d40c591da8ba99d1`.
Entrypoint fixe : `/usr/bin/python3 -B /app/onepass-variable/onepass_fifo_variable_profile.py`.
Le profil court précédemment qualifié conserve son image distincte.

## Entrées et manifeste

`/inputs/manifest.json` (256 Kio maximum) est un objet JSON version 2, à champs
uniques, `version`, `sample_rate`, `output_samples`, `parts`. Fréquence fixe
48000. `parts` contient entre 1 et 1000 entrées ordonnées ; **le nombre inclut
les silences**, pas seulement les fichiers. Chaque entrée représente entre 1 et
2 880 000 échantillons (60 s). La somme doit égaler `output_samples`, au maximum
345 600 000 échantillons (2 h de piste retimée, sous réserve du quota de
sortie). Types et champs sont stricts :

```json
{"version":2,"sample_rate":48000,"output_samples":96000,"parts":[
  {"kind":"audio","name":"part-0000.flac","size":1234,"sha256":"<64-hex>","samples":48000},
  {"kind":"silence","samples":48000}
]}
```

Pour une partie audio à l'indice `i` du manifeste, le seul nom admis est
`part-%04d.flac` avec cet indice, même après un silence. Taille positive au plus
16 Mio, SHA256 minuscule et nombre d'échantillons décodés vérifiés. Le silence
n'a aucun fichier d'entrée ; il est recréé avec une longueur exacte. À
l'admission, le courtier doit contrôler que l'ensemble des fichiers correspond
exactement aux seules parties `audio`, sans nom ou paramètre libre. Une borne
de 128 n'est pas suffisante pour garantir 2 h : des lots inférieurs à 60 s sont
inévitables quand chaque composition accepte trois prises au plus.

Le manifeste et les lots doivent être rendus réellement **immuables** pendant
l'opération, liés à son identité, et recopiés ou épinglés sous une réservation
physique contrôlée. Un simple montage RO et le double hash du producteur ne
prouvent pas l'absence de modification concurrente. L'application candidate
`prepareVariableAudioInputs` prépare ce format à partir d'intervalles locaux,
rejette les trous, empreintes erronées et faux silences, mais n'effectue pas la
soumission et ne confère pas cette immuabilité.

## Sorties, ressources et reprise

Le courtier crée **deux FIFO fixes** `/outputs/voice.flac` et
`/outputs/result.json`, et ouvre leurs lecteurs avant de lancer le producteur.
`voice.flac` reçoit un seul flux FLAC mono s16 48 kHz, plafonné à 805 306 368
octets (768 Mio). `result.json`, inférieur à 2048 octets, suit la fermeture du
flux et indique version 1, `manifest_sha256`, `size`, `sha256` et `samples`.
Le reçu n'est pas atomique côté FIFO : le courtier doit lire jusqu'à EOF,
refuser une troncature et vérifier les cinq champs.

Le courtier réserve physiquement la sortie sur ext4 et **toutes les entrées**
avant admission, plus les autres réservations simultanées, en respectant son
plancher disque. Les maxima par fichier ne sont pas une promesse d'admission :
1000 fichiers de 16 Mio représenteraient jusqu'à 15,625 Gio d'entrées. Prévoir
une limite agrégée explicite et refuser avant démarrage lorsque la place manque.
768 Mio est un plafond de sortie et non une mesure de parole réelle : une
piste très peu compressible peut le dépasser et doit alors échouer
sans résultat publié. La limite de mémoire du conteneur est distincte.
Une source vidéo de 2 h peut produire une piste retimée de plus de 2 h : le
candidat la refuse également, avant génération ; une prise en charge de ce cas
nécessite une qualification et une décision distinctes.

Conteneur sans réseau, UID non privilégié, racine RO, 2 CPU, 1 Gio RAM, 128
processus, délai global administré et `/tmp` borné. Les seuls fichiers audio
temporaires du conteneur sont de petits FLAC de silence par durée distincte :
64 Kio maximum chacun et 32 Mio cumulés, plus une liste de fichiers. La sortie
vocale complète ne passe pas par tmpfs ; le courtier en possède la seule copie
réservée. À l'échec, en cas de FIFO bloquée ou de dépassement de quota, arrêter
tout le groupe de processus, rejeter le partiel, nettoyer et ne pas ACK. Le
producteur attend au plus 30 s une écriture FIFO bloquée ; le superviseur doit
également appliquer un délai global. En reprise, clé idempotente liée à
propriétaire/projet/génération/pin/manifeste, réutilisation des lots validés et
nouveau flux intégral ; pas de reprise au milieu d'un FLAC. Vérifier le SHA du
flux et décoder intégralement pour contrôler la longueur avant checkpoint et ACK.
Annulation durable et nettoyage des réservations à qualifier côté courtier.

## Vérifications et limites

- Tests Python hors réseau : 130 entrées dont 129 silences, deux FIFO, SIGKILL
  du producteur et de son encodeur, nouvelle tentative, reçu SHA et PCM exacts.
  Le profil court FIFO précédent passe également sa régression.
- Manifeste Go : deux heures réparties en 131 intervalles avec silence, refus
  d'une lacune et d'un fichier fourni pour un silence ; test sans courtier.
- Essai synthétique ext4 borné sur l'annexe : **132 parties, 7200 s**, dont
  une seconde de tonalité et le reste en silence. Après SIGKILL, reprise et
  comparaison PCM intégrale : 345 600 000 échantillons exacts ; FLAC
  1 004 107 octets ; réservation physique 805 306 368 octets ; reprise 4,273 s ;
  pic cgroup 37 163 008 octets. Aucun encodage vidéo. Volume de qualification
  vérifié par `findmnt` avant essai et temporaires retirés après.
- L'image construite a été exécutée hors réseau sur tonalité + silence ; ses
  deux FIFO, son reçu et son PCM ont été vérifiés. Après fixation de la borne
  stricte à deux heures, l'image reconstruite a repassé le test FIFO variable,
  interruption, reprise et refus d'un échantillon au-delà de deux heures. Un
  plafond réduit à 64 octets dans le test a également provoqué un échec sans
  émission de reçu ; cela vérifie le mécanisme, pas un débordement réel de 768 Mio.

Ces résultats sont synthétiques et ne prédisent pas taille, temps, charge,
transitions ou intelligibilité d'une conférence réelle. Ils ne qualifient pas
un profil courtier, la reprise après SIGKILL du worker complet, le VAD aux
frontières, ni la publication vidéo longue. Aucun raccord au worker public ni
activation production. Le SIGKILL du worker complet avec le vrai courtier doit
être testé après installation du contrat et d'une base/journal persistants.
