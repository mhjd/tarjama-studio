# Canal permanent YouTube — livraison du 3 octobre 2026

Contrôle final : **2026-10-03 16:55:52 UTC**. Le propriétaire a autorisé
l'intégration permanente, les quotas/nettoyages par téléchargement et les tests
successifs/simultanés. Le profil `tarjama-download-v1` est maintenant activé avec
l'image précédemment qualifiée ; aucune modification des projets, aucun appel IA,
aucun redéploiement des services web, DB ou identité.

## Configuration livrée

- Image Docker : `sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`.
- Import disponible : `preview.local/atelier/media@sha256:b6cf1b1ee671990c350e85d14b987a35036889278512df0b64dc3e1bf082b908`.
- Nouveau service `vps-interpreter`, utilisateur/groupe dédiés, sans Docker ni
  accès aux certificats/configurations privés du courtier. Démarrage au boot,
  `Type=notify` ; le courtier attend la disponibilité de sa socket.
- Le courtier crée un processus/canal privé par ID avant le relais Docker et le
  retire après collecte/échec/annulation. Socket de contrôle non montée dans les
  workers, contrôle de l'identité Linux des appelants ; root et vps-jobs seulement.
- Deux fetchs maximum du même URL, 10 s chacun /20 s cumulées, corps2Mio,
  un fetch à la fois par téléchargement. Pas de quota partagé ni remise à zéro
  sur `start` répété. Nettoyage de secours après durée du job +120 s.
- Gestionnaire limité à deux opérations et512Mio/2CPU/96tâches. Tarjama conserve
  **une opération à la fois en production**, worker1536Mio/2CPU/128PID,
  durée1800s et média1Gio. La simultanéité a été testée dans un courtier privé.
- TLS, DNS public épinglé, WARP, familles de destinations et chemin Google précis
  inchangés par rapport à la qualification autorisée. Google CONNECT reste refusé.
  Aucun changement firewall, AppArmor global, sysctl ou permissions d'agent.

Sources administrées : `services/interpreter-channel/manager.py`, intégration
`services/isolated-jobs/{model,runtime}.go`, rôle `roles/isolated_jobs`, catalogue
`vars/isolated-media.yml`. Installation et mises à jour par `isolated-jobs.yml`.
Le code de la candidate Tarjama n'a pas changé pendant cette intégration.

## Vérifications

- Suite Go du courtier PASS, y compris protocole start/stop et refus d'une socket
  autre que celle du job demandé. `TMPDIR=/tmp` nécessaire sur Mac pour limiter
  la longueur des chemins Unix.
- Cinq tests de cycle de vie PASS Mac/Linux : quotas indépendants, opérations
  successives et simultanées, idempotence, refus des quotas réinitialisés,
  capacité/expiration, crash, arrêt/reprise, échec de création de processus.
- Les sept tests de façade et45tests candidat étaient déjà qualifiés avant
  l'intégration ; leur politique et image n'ont pas changé.

Essais réels, source de contrôle `b1MKJ5gHig0` :

| Parcours | Vidéo | Audio | Résultat |
|---|---:|---:|---|
| Successifs, collecteur diagnostic |16,333s|15,301s|PASS|
| Simultanés, collecteur diagnostic |16,376s|14,844s|PASS|
| Simultanés, commande exacte de production |16,362s|15,352s|PASS|
| Profil activé, courtier et compte de service réels |16,400s|15,335s|PASS|

Deux canaux simultanés réellement observés. Pour les trois premières paires,
assemblage AV1/Opus114,961s et décodage début/milieu/fin PASS. Les empreintes des
pistes sont identiques dans les quatre paires. La qualification Sirat complète
(3612,841s) reste documentée dans le rapport précédent, sans nouveau téléchargement
Sirat dans cette intervention.

Preuves privées, filtrées, conservées avant ACK :

- `/var/lib/vps-admin-evidence/bgutil-real-20261003T164324Z/` : six téléchargements,
  états, diagnostics, médias, assemblages, deux canaux et nettoyage final.
- `/var/lib/vps-admin-evidence/bgutil-real-20261003T164914Z/` : annulation et délai
  synthétiques via le vrai moteur, une opération à la fois ; aucun réseau utilisé.
- `/var/lib/vps-admin-evidence/interpreter-production-20261003T164944Z/` : deux
  téléchargements via le profil réellement activé, empreintes et ACK.
- `/var/lib/vps-admin-evidence/interpreter-permanent-20261003/` : contrôle final,
  sources de l'intégration et retour arrière privé (contient des configurations
  sensibles ; ne pas transmettre ce sous-dossier dans une conversation).

Accès : connexion codex à la socket de contrôle refusée par permissions ; même
l'identité du gestionnaire, propriétaire de la socket, est refusée par contrôle
`SO_PEERCRED`. Le gestionnaire ne peut pas lire la clé ou configuration du courtier.

Contrôle final : services interpréteur/courtier/relais actifs, interpréteur activé
au boot, aucun répertoire d'opération résiduel ; Docker ne conserve que vps-warp.
Courtier `active=0`, `draining=false`. Comparaison avec la sauvegarde initiale :
seuls l'image/proxy du profil de téléchargement et la nouvelle adresse de contrôle
changent dans la configuration ; autres profils, limites et credentials inchangés.
Binaire final SHA256 :
`a04e3796e1a34dce75bff7e12ec51f4191c7092ecc3fcd4de871ae75aedf8eea`.

Une demande séparée de pause des soumissions pour le test synthétique a été
refusée par le contrôle automatique : elle n'a pas été exécutée. Ce test a été
adapté pour fonctionner sans pause, avec une seule opération privée à la fois.
Les mises à jour du service ont suivi le provisionnement normal et ses garde-fous.

## Reprise Tarjama

Aucune commande manuelle de lancement du canal et aucun changement de recette
nécessaires. Utiliser le profil existant avec `url` et `track`, récupérer `media`,
vérifier l'empreinte, puis ACK selon le protocole habituel. Les requêtes sont
inchangées. Les diagnostics doivent être conservés avant ACK en cas d'échec.

Cette qualification démontre le fonctionnement observé, pas une garantie contre
les changements ou blocages futurs de YouTube. Un crash du gestionnaire interrompt
ses canaux et échoue fermé ; aucun repli direct ni réinitialisation transparente
d'un quota. La reprise applicative d'un échec reste du ressort du protocole de jobs.

## Exploitation et retour arrière

Voir `skills/setup-ovh-vps/references/interpreter-channels.md` dans le dépôt VPS
pour une installation neuve, migration, quotas, nettoyage et contrôles. Le skill
de déploiement et ses références API ont été mis à jour et installés par Ansible.
Les preuves et images se transfèrent séparément ; les secrets ne sont pas versionnés.

Retour arrière : les configurations et le binaire d'origine sont dans le dossier
privé `rollback/` de cette intervention. Préférer restaurer dans le catalogue le
proxy `atelier-media-filter` et l'ancienne image
`sha256:76c8571d850066a9ddc74310ec5fee7b6fc27d53ca68a19d09c23a0c5b54007c`,
puis provisionner après fin des opérations. Désactiver le gestionnaire seulement
après retrait de toute référence et fin des canaux. Ne pas restaurer à chaud
pendant un traitement et ne pas supprimer les preuves.
