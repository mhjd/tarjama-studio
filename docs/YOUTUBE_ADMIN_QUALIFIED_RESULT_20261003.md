# Qualification administrateur du téléchargement, 3 octobre 2026

Le propriétaire a confié la résolution de bout en bout, code candidat compris,
sans élargissement des permissions réseau ni activation en production.
Source de départ : Tarjama `6301ee6`, branche `web-vps`.

## Corrections et preuves intermédiaires

- Nouvelle candidate construite après revue des diagnostics v4 ; 45 tests hors
  réseau PASS en conteneur (12,809 s), dont quatre tests supplémentaires couvrant
  les étapes d'échec, premier diagnostic conservé, exceptions HTTP typées et
  absence de marqueurs sensibles. Commit application `28178d4`.
- Docker : `sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`.
- Import : `preview.local/atelier/media@sha256:b6cf1b1ee671990c350e85d14b987a35036889278512df0b64dc3e1bf082b908`.
- 16:12:51 UTC : échec extraction `transport_error`, avant disponibilité du
  provider. Preuves `/var/lib/vps-admin-evidence/bgutil-real-20261003T161251Z`.
- Cause démontrée dans la façade de qualification : rejet CONNECT HTTP/1.0,
  alors que Python de l'image émet exactement ce protocole. Test synthétique
  échoue avant correction (403), passe après correction. Sept tests de façade
  PASS sur Mac et Linux ; Google CONNECT, IP privées, port 80, routes libres
  et POST HTTP/1.0 restent refusés. Aucun élargissement de destinations.
- Correction `services/interpreter-channel/facade.py` appliquée par
  `interpreter-qualification.yml -e interpreter_network_approved=true`, uniquement
  au service temporaire. Les profils et services de production ne changent pas.
- 16:15 UTC : vidéo b1MKJ5gHig0 téléchargée en 16,108 s ; token fourni et fetch
  interpréteur réussis. 11770868 octets, SHA256
  `f0e308cbb9eb787425a4637d7a26b08b976abac580a433451af4f86453fac135`.
  Preuves `/var/lib/vps-admin-evidence/bgutil-real-20261003T161500Z`.
- Le pilote de test réservait un seul enregistrement (`max_jobs` inclut les
  historiques acquittés), bloquant le second job. La limite du courtier privé
  est passée à quatre enregistrements, exécution toujours séquentielle et
  aucune modification du courtier de production. La vidéo vérifiée est réutilisée
  sans nouveau téléchargement pour terminer audio/mux/décodage.

## Reproduction et migration

Sur un VPS neuf : installer d'abord le courtier, Docker, le relais WARP et les
protections selon le guide principal. Importer l'image candidate qualifiée ;
ne pas remplacer le profil métier. Le playbook temporaire nécessite une
approbation ciblée existante pour le mode réseau ; il reste hors `site.yml`.
`run.py` lit la configuration locale du courtier, crée une identité temporaire
et conserve ses preuves en répertoire administrateur 0700. Aucun secret ne doit
être transféré dans le dépôt. `CANDIDATE_IMAGE` impose un identifiant immuable.
`RESUME_VIDEO` est un mécanisme spécifique aux preuves de cet essai, pas une
étape d'installation générique. Retirer le service avec
`ansible-playbook interpreter-qualification.yml -e interpreter_remove=true`.
Les médias et rapports sont des preuves à conserver séparément, pas une
configuration Ansible ou des données applicatives à migrer automatiquement.

## Résultat complet

Preuves finales : `/var/lib/vps-admin-evidence/bgutil-real-20261003T161640Z`.
Diagnostics collectés avant ACK et empreintes vérifiées après transfert.

| Source | Vidéo | Audio | Assemblage et trois décodages | Durée média |
|---|---:|---:|---:|---:|
| b1MKJ5gHig0 | 16,108 s (preuve précédente réutilisée) | 16,102 s | PASS, 3,616 s | 114,961 s |
| YuV8IY-Bgoc (Sirat) | 22,132 s | 20,132 s | PASS, 5,428 s | 3612,841 s |

Les deux assemblages contiennent AV1 + Opus. FFmpeg a décodé deux secondes
au début, au milieu et à la fin, sans réseau, avec `-xerror`.

- Premier assemblage : 13317063 octets,
  SHA256 `c4b0b96f7863b58cd60898403d3b1d7eb636bc86b1f1f0683c086fda8d76110d`.
- Sirat : 176657534 octets,
  SHA256 `c2106a1a39b2fbd2cbb624cca75f8aa7ba08f4f3d7ce3a043d90d3dd99b9dd25`.

Chaque téléchargement a confirmé disponibilité/invocation du provider, token
non vide fourni, un fetch interpréteur réussi et sortie yt-dlp 0. Aucun jeton,
challenge, URL signée ou corps interpréteur n'est inclus dans les rapports.
Les limites, TLS, WARP, restrictions de destinations et protections du conteneur
sont conservées. Aucun appel IA ou modification de projet utilisateur.

**Conclusion : candidate qualifiée sur ces deux parcours réels.** La cause du
premier échec de cette itération est démontrée : incompatibilité CONNECT de notre
façade temporaire. Cela ne prouve pas que tous les anciens 403 ou anti-robot avaient
cette cause, ni une disponibilité durable de YouTube. Pas de bascule production.
La mise en production nécessite une revue distincte : intégrer le canal avec
cycle de vie/quota par opération, plutôt que transformer ce service de test
mono-opération en service partagé permanent. L'import d'image seul ne suffit pas.


## Nettoyage vérifié

Ansible a retiré unité, code et sockets temporaires. Vérification finale :
`vps-jobs` et `vps-jobs-relay` actifs, `active=0`, `draining=false` ; seul
`vps-warp` reste dans Docker. Le pilote a vérifié l'identité octet par octet de
la configuration de production avant/après. Dépôt application propre après les
commits ; commits locaux sur `web-vps`, non poussés par cette intervention.
