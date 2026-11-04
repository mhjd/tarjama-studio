# Qualification du producteur de piste finale — proposition

Hors production. Le constructeur Go `composeAudioBatches` et le profil Python
`onepass_final_profile.py` sont deux candidats séparés : le premier ne lance pas
encore le second. Les sources, identifiants et checkpoints utilisateur ne sont
pas autorisés pour cet essai.

Le candidat image `tarjama-onepass-final:qualification-20261104`, ID Docker
local `sha256:97a9bed6b6642c8b4b425436e44985ae382ab15709d541c00801556fd6aa3b76`,
utilise l'entrypoint fixe `/usr/bin/python3 -B /app/onepass_final_profile.py`.
C'est un ID local, pas un digest de registre. L'image a réussi un test hors
réseau avec deux lots synthétiques et comparaison PCM intégrale. Le même code
monté en lecture seule a réussi un test d'une heure synthétique avec SIGKILL et
reprise sur l'espace de l'annexe ; voir `DUBBING_RECOVERY_LONG_20261104.md`.

## Contrat d'essai proposé

- Entrées en `/inputs` : `manifest.json` puis les seuls noms
  `part-0000.flac`, `part-0001.flac`, etc. Le manifeste version 1 est celui de
  `finalAudioPlan` : fréquence 48000, somme des échantillons et, pour chaque
  partie dans l'ordre, nom, taille, SHA256 et nombre exact d'échantillons.
  Chaque partie fait au plus 16 Mio et 60 s ; 1000 parties au maximum. Le
  manifeste est limité à 256 Kio. Ces bornes ne garantissent pas que les
  capacités physiques nécessaires soient disponibles.
- Les octets d'entrée doivent être **réellement immuables** pendant la lecture,
  pas seulement montés en lecture seule. Ils doivent correspondre aux lots
  acquittés et à l'identité du projet, de la génération, du pin et du plan.
  Une comparaison SHA avant/après ne remplace pas cette garantie. Aucun nom de
  chemin libre, commande client ou montage de toute la bibliothèque.
- Sorties dans un répertoire `/outputs` privé par opération : `voice.flac` et
  `result.json` après finalisation. Ce dernier contient la version, le SHA du
  manifeste, la taille et le SHA du FLAC, et son nombre d'échantillons. Le
  partiel est réservé physiquement à 256 Mio avant l'encodage ; une sortie trop
  grande échoue sans publication. Vérifier décodage et empreintes côté courtier.
- Prévoir réservation **globale** tenant compte simultanément des entrées,
  du FLAC temporaire et de la sortie finale vidéo, et respecter le plancher
  de disque administré. Le plafond FLAC de 256 Mio n'a pas été qualifié sur
  des voix réelles longues : refuser proprement si insuffisant, ne pas annoncer
  une prise en charge de deux heures sur cette seule base.
- Isolement de qualification : réseau coupé pour l'encodeur, racine RO, UID
  non privilégié, 2 CPU, 1 Gio RAM, limite de processus et délai bornés ; aucun
  secret dans le conteneur. Le superviseur possède la réservation, le journal
  et le nettoyage. L'encodeur ne choisit ni commande ni chemin.
- Clé idempotente dérivée de l'identité du travail et du SHA du manifeste ;
  conflit si les entrées changent. Persister l'intention avant création, puis
  le résultat vérifié avant ACK. Après crash, ne jamais exposer un partiel ;
  conserver les lots validés et recommencer la passe finale si nécessaire.
  Annulation durable et nettoyage ciblé, y compris réponse perdue.
- Avant toute publication vidéo, revérifier version, génération et bail en
  transaction. Le courtier ne reçoit pas d'accès PostgreSQL. Le FLAC final doit
  être transmis au rendu direct et au VAD avec identité vérifiée, sans copie
  non bornée ni élargissement des accès. Le VAD actuel est limité à une durée
  courte : la concaténation et la continuité des régions de fenêtres longues
  restent à concevoir et qualifier.

## Premier essai

Prévoir d'abord deux lots synthétiques courts issus des profils existants et une
base PostgreSQL isolée, avec interruption avant la fin, redémarrage puis
comparaison PCM intégrale ; inclure annulation et refus d'entrées modifiées.
Le constructeur Go vérifie déjà sous bail les checkpoints acquittés, mais les
lots entièrement silencieux sont volontairement refusés : un producteur borné
reste nécessaire pour ces intervalles. Ne pas augmenter de quota ou activer
le profil dans atelier pendant cette qualification.

Le candidat applicatif `prepareTwoLotFinalInputs` prépare désormais ce cas à
deux lots : noms fixes, bornes, SHA, tailles, somme des échantillons et refus
des liens symboliques sont testés hors réseau. Cette préparation ne lance pas
le courtier, ne rend pas les octets immuables et n'est pas raccordée au worker.
Le profil administrateur définitif et son contrat de transport restent à
vérifier avant de brancher la soumission.

## Variante FIFO distincte, candidate hors production

Image locale `tarjama-onepass-fifo:qualification-20261104`, ID Docker
`sha256:dd7878c5b9126410f632cab1308bb59ea1df95726cca5307524307247445fd2c`
(ID local, pas digest de registre). Le profil court sur fichier reste distinct.
Entrypoint fixe `/usr/bin/python3 -B /app/onepass-fifo/onepass_fifo_profile.py`.
Entrées et validation du manifeste/parties identiques au candidat précédent.
Le courtier crée `/outputs/voice.flac` comme FIFO et ouvre son lecteur avant le
producteur. Le producteur refuse une sortie non FIFO ou un lecteur absent,
envoie un unique FLAC dans le flux (plafond 256 Mio) et écrit `result.json`
atomiquement après EOF. Le résultat comprend le SHA du manifeste, le nombre
d'échantillons annoncé, la taille et le SHA du flux. Le producteur ne crée pas
de fichier audio préalloué, ni de FLAC final régulier dans son conteneur.

Le courtier doit réserver et conserver **sur disque** sa propre sortie, limiter
le flux, vérifier son SHA et décoder le FLAC pour contrôler les échantillons
avant de le rendre visible et avant ACK. Il refuse tout résultat absent,
incohérent, incomplet ou issu d'un producteur interrompu ; une relance repart
des lots avec une FIFO et une réservation fraîches. Le producteur vérifie les
lots mais ne peut pas vérifier les octets reçus par le courtier. Le montage RO
ne suffit pas à garantir l'immuabilité des entrées. Prévoir délai global et
arrêt de tout le groupe de processus par le superviseur ; une écriture FIFO
qui ne progresse plus pendant 30 secondes échoue aussi côté producteur.

Essais locaux sans réseau : lecteurs FIFO absents refusés ; SIGKILL du producteur
et de son encodeur après premiers octets sans `result.json` ; relance puis
comparaison PCM intégrale, SHA et échantillons réussis. L'image elle-même a
ensuite produit deux lots synthétiques via FIFO, avec reçu SHA et PCM exacts.
Les temporaires ont été retirés. Aucun essai avec le courtier administrateur,
aucune piste longue réelle, aucune qualification après panne du nœud ni activation
de production ; ces essais sont encore à faire.

**Qualification administrateur puis raccord applicatif :** le profil privé
`tarjama-onepass-fifo-2-test-v1` a été installé avec l'image ci-dessus. Le test
administrateur a vérifié la réservation ext4, le FLAC, le PCM, le reçu et l'ACK,
ainsi que le refus d'un manifeste modifié et l'annulation en staging.

Le test applicatif `TestSourceComposeVADLiveSynthetic`, avec les variables
`TARJAMA_AUDIO_CHAIN_BATCHES=1` et `TARJAMA_AUDIO_CHAIN_FIFO=1`, a ensuite
appelé ce vrai profil par mTLS depuis un conteneur non privilégié, avec
PostgreSQL isolé : cinq prises synthétiques, deux lots continus, 11 s ; PCM
comparé intégralement, réponse ACK volontairement perdue puis reprise et rejeu
du checkpoint ; reçu local altéré refusé. Durée totale 27 s. Le pin synthétique
a été retiré après succès. Aucun modèle, média utilisateur ou worker public.
Cette reprise simule une réponse ACK perdue, pas un SIGKILL du worker réel.
Une seconde exécution (26,01 s) a utilisé le constructeur applicatif
`composeAudioBatches` pour créer et checkpoint-er les deux lots, puis l'a
rejoué avant l'appel FIFO ; elle a répété les mêmes vérifications PCM, ACK et
reçu altéré. Le constructeur n'est toujours pas appelé par le worker public.

L'adaptateur `onepassFIFOTwoAudioBatches` est réservé au profil de test et ne
modifie pas la sélection en production. Son identité couvre le profil, le pin,
le plan et le manifeste. Le reçu est vérifié avant checkpoint et de nouveau
avant ACK et à chaque rejeu. Le profil reste limité à deux lots : les silences
entiers, le VAD long, la réservation globale, le transport d'entrées longues,
la reprise de bout en bout et la publication restent à qualifier.
