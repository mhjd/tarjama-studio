# Suite administrative ciblée — piste longue hors production

Le flux TAR court est raccordé au vrai courtier de qualification. Les preuves,
y compris le SIGKILL du processus worker après ACK distant, sont dans
`DUBBING_TAR_STREAM_FEASIBILITY_20261104.md`. Le cache client est volontairement
limité à 16 Mio ; il ne faut pas simplement le porter à 768 Mio sur le disque
principal, ni utiliser l'espace audio temporaire de qualification pour des
checkpoints durables.

## Livraison durable de la piste FLAC

Proposer et qualifier, sur données synthétiques et hors atelier, un handoff
privé du `voice.flac` vérifié (maximum 768 Mio) et de son reçu lié au job,
au manifeste, à la taille, au SHA et au nombre d'échantillons. Une remise
sans copie par lien dur sur un même montage, puis PV RO dédié, peut reprendre
la topologie déjà qualifiée pour les MP4 si son confinement et ses quotas sont
adaptés à l'audio. Le nom est dérivé de l'identifiant opaque du job par le
courtier ; aucun chemin ni nom arbitraire fourni par le client, aucun accès
PostgreSQL pour le courtier.

La sortie et `parts.tar` doivent rester réservés simultanément avant admission
(jusqu'à 768 Mio + 1 Gio, plus marge et autres jobs). Le résultat reste privé
jusqu'au checkpoint applicatif sous version/génération/pin/bail, suivi de l'ACK.
Définir GET/idempotence, cas réponse perdue, tombes d'annulation, nettoyage
ciblé, redémarrage et rétention ; ne pas exposer un partiel. Préserver les
diagnostics d'échec avant ACK. Le raccord applicatif demandera une transaction
fencée et une réconciliation explicite ; le simple montage RO ne suffit pas.

## VAD de la piste longue

Le VAD actuellement intégré accepte des fichiers courts ; qualifier une lecture
de fenêtres bornées depuis la piste FLAC immuable remise, sans chargement de la
piste entière en mémoire ni nouvelle copie intégrale. Le reçu doit relier SHA
de piste, début et nombre exact d'échantillons. Les fenêtres à la fin et aux
frontières doivent être comparées au décodage continu ; le chevauchement et la
fusion des régions VAD seront définis côté application puis testés séparément.
Une seule demande ne doit pas conférer un chemin libre à l'exécuteur.

Avant de prévoir 1–2 h utilisateur, mesurer les besoins réels, la pression
mémoire et l'effet sur les autres services : un essai synthétique de bruit 2 h
a atteint la limite cgroup de 1 Gio. Les limites du profil et de la réservation
doivent être qualifiées sans élargir la production. Aucun déploiement ni backfill
de médias réels n'est demandé.
