# Qualification privée admission et tombe par clé

Candidat uniquement. Pas de Qwen, de média utilisateur ni de service public. Le nouveau client de tombe est préparé et le réconciliateur a une variante explicitement opt-in pour qualification ; le worker public ne l'active pas.

## Contrat de tombe

`POST /v1/jobs/cancel-by-key`, mTLS et token tenant, JSON `{"key":"dub-<64 chiffres hexadécimaux>"}`. Réponse JSON `{"fence":"closed"}` avec, si une opération a été acceptée, `job_id` et `job_state` (un éventuel `key` est contrôlé). `fence=closed` signifie tombe déjà persistée ; une création ultérieure de même clé renvoie 409 avant réservation. Un job déjà accepté doit rester retrouvable par `job_id` au rejeu, y compris après redémarrage et ACK. La réponse qui ne mentionne aucun job doit garantir qu'aucune création déjà en vol ne peut matérialiser un job après la fermeture du fence. Les autres tenants ne voient ni ne modifient cette tombe.

Une tombe ne prouve pas la fin d'un job existant. L'application persiste alors son ID, effectue GET puis annulation/réconciliation et ACK séparément ; elle ne retire l'intention locale qu'après terminal/ACK. S'il n'y a pas de job et que le fence est fermé, elle retire l'intention locale. Une réponse perdue est rejouée avec la même clé. L'ancien mode, qui conserve les intentions à ID inconnu sans les recréer, reste le mode par défaut tant que cette variante n'a pas été qualifiée avec le vrai courtier.

## Profils synthétiques requis sur le seul courtier privé

Le test `TestDubbingAdmissionPrivateMTLS` exige trois profils **sans modèle, sans média et sans accès utilisateur**, entrées/paramètres vides :

- `tarjama-admission-503-test-v1` : POST de création répond toujours 503 avant création et réservation ; la clé reste clôturable par tombe.
- `tarjama-idempotence-test-v1` : deux POST de même clé/définition renvoient le même ID en staging ; annulation par clé ferme le fence, entraîne une fin terminale acquittable, puis POST tardif répond 409.
- `tarjama-capacity-timeout-test-v1` : création puis start provoquent à brève échéance, sans conteneur modèle, `state=failed`, `error=capacity_wait_timeout`, sorties vides ; GET après ACK conserve `state=acknowledged`, `final_state=failed`, cause identique et sorties vides.

Ces noms sont réservés au profil privé de qualification et doivent être installés/retirés par l'administrateur. Aucun profil de production ne doit être modifié. La durée synthétique doit tenir dans 90 secondes pour l'ensemble du test.

## Exécution administrateur après revue

Dans un pod privé restricted, sans worker public, PostgreSQL jetable en sidecar loopback et identité mTLS dédiée : compiler le binaire Go de tests à partir du commit candidat, puis exécuter uniquement `TestDubbingAdmissionPrivateMTLS`. Le test refuse si `APP_MODE` n'est pas `test`, si la base n'est pas `qualification` sur `127.0.0.1`/`localhost`, ou si l'adresse n'est pas `https://10.42.0.1:40007`. Monter les fichiers de certificat, CA, clé et token privés en lecture seule ; ne pas les afficher.

Variables nécessaires : `TARJAMA_ADMISSION_LIVE=private-synthetic-broker-and-db`, `APP_MODE=test`, `TEST_DATABASE_URL` pointant sur le sidecar jetable, `TARJAMA_ADMISSION_BROKER_URL=https://10.42.0.1:40007`, et les chemins montés `TARJAMA_ADMISSION_TOKEN_FILE`, `TARJAMA_ADMISSION_CA_FILE`, `TARJAMA_ADMISSION_CERT_FILE`, `TARJAMA_ADMISSION_KEY_FILE`. Commande du binaire compilé :

```sh
./dubbing-admission-private.test -test.run '^TestDubbingAdmissionPrivateMTLS$' -test.v -test.timeout 120s
```

Le test crée uniquement un schéma `test_<identifiant>` dans la base jetable, le supprime à la fin, et vérifie 503, même clé/même ID, tombe rejouée, 409 tardif, fin/ACK du job staging, puis timeout de capacité, ACK, nouvelle clé et conservation de deux checkpoints synthétiques. Il ferme ses clés de courtier en fin de test ; conserver le journal et réconcilier les clés si le test est tué ou si le nettoyage échoue. Pas de création de job Tarjama utilisateur, pas de montage de la bibliothèque atelier.

`TestAdmissionMigrationsOnPrivateCopy`, avec `TARJAMA_MIGRATION_COPY_TEST=loopback-qualification`, vérifie séparément les migrations 019, 020 et 021 dans l'ordre du système de fichiers embarqué, leur présence unique et une seconde exécution idempotente, dans un schéma jetable sur cette base loopback. Il ne faut pas utiliser ce test sur la base active. Les migrations ont déjà été exercées ensemble sur PostgreSQL jetable dans les tests locaux ; aucune migration de production n'a été lancée. Une restauration représentative privée reste nécessaire avant release pour le nouveau binaire.

Un binaire de test compilé depuis cette candidate se trouve sur l'annexe : `/srv/vps-storage/tts-release-build-20261105/dubbing-admission-private.test`, mode 0755, SHA256 `ac1b13475a392fd25dc6b1f653e21bead12d1de8b26ba98ceec336a574110fce`. Il peut être incorporé à une image de test privée compatible avec UID 10001 ; il ne s'agit pas d'une image de release. Il a été compilé sans créer d'image Docker. La qualification mTLS réelle n'a pas encore été exécutée : les trois profils de simulation et le contrat de tombe doivent d'abord être installés dans le courtier candidat privé par l'administrateur.
