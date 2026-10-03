# Livraison regroupée — client interpréteur BgUtils, 3 octobre 2026

## Résultat et périmètre

L’image cliente distincte est construite, testée hors réseau et importée par digest. Elle remplace uniquement le fetch de l’interpréteur dans le BgUtils épinglé par un client du canal administrateur. L’observateur v4 reste un rôle séparé qui s’arrête avant fetch.

Entrées lues : `BATCH_INTEGRATION_20261003.md` et `BATCH_RESULT_20261003.md` dans `/home/codex/.tarjama-youtube-admin-20261001/`. Le paquet `interpreter-integration-20261003.tar.gz` a pour SHA256 `a897c35df4d78efb126b2c94db0cc04da4f4455e10e7b5ba5b06608e6ca6b610` ; ses13empreintes internes ont été vérifiées. Les trois fichiers de fixture nécessaires sont versionnés, inchangés, sous `web/backend/internal/bgutilcandidate/fixtures/services/`. Leurs empreintes sont vérifiées dans les tests. Le récupérateur n’est pas installé par cette image ; ces fichiers servent exclusivement aux tests synthétiques.

Aucun fetch réel, token réel, média externe, appelIA, export utilisateur, modification réseau/profil/recette ou activation de production. Le téléchargement audio+vidéo réel reste à qualifier après l’approbation regroupée administrateur. Un test synthétique de client ne prouve pas que YouTube acceptera les tokens.

## Artefact immuable

Image cliente importée, plateforme linux/amd64 :

```text
preview.local/atelier/media@sha256:b05a6686e709b3623782bb3febd6bda30db157dd0c276f7fa1f0e2d2cba170de
```

Docker ID :

```text
sha256:ec77f27e983faaae97cfc322dce10891f2859ef37a2291c7a286736cbf5d18cb
```

Tag local mutable : `tarjama-media:bgutil-client-20261003`. Utilisateur10002:10002. Entrypoint sans CMD :

```text
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-collector.py
```

Le collecteur exige les arguments de téléchargement déjà bornés par `main.arguments`, pas des flags libres. Listes JSON prêtes pour les deux sources et pistes prévues : `web/.cache/interpreter-client-20261003/qualification-argv.json`. Ne pas appeler ces listes sans l’accord réel requis. Elles ne constituent pas un profil activé. Le chemin `/app/download-diagnostic/main.py` reste disponible pour le téléchargement fixe ; pour préserver les preuves de qualification, utiliser le collecteur qui l’encapsule, et conserver le résultat avant ACK.

Les versions sont inchangées : fournisseur2.0.0 au commit37169ee2656e08c5c2e5dc9df4c598c0cb4c88a8/archive vérifiée, bgutils-js4.0.3, Node22.23.2, yt-dlp2026.09.27.232945 et base Dockerb4351ef96ffcdfd3a20f5efda2506c76e313aa6ced72d3a020e0a360fc834d31. Aucun nouveau package.

## Client et patch

`interpreter-client.cjs` utilise directement le client HTTP Node vers `127.0.0.1:18080`, POST origin-form `/interpreter`, seul champJSONurl, longueur UTF-8 explicite, Connectionclose, aucun proxy ambiant/auth/cookie/Expect/Transfer-Encoding, aucun retry ou suivi de redirection.

Validation locale conservatrice : origine brute exacte et règle complète `/js/th/[A-Za-z0-9_-]{1,256}\.js`, après contrôle de canonicalité. Elle ne remplace pas la validation indépendante du récupérateur et ne donne aucun droit réseau. Autre origine, bg, sorry, query/fragment même vide, encodage, port, userinfo, sous-segment et variable hors borne sont refusés avant requête.

Délai client absolu12s, inclus dans le timeoutprovider20s inchangé. Le récupérateur conserve son propre délai10s. Succès HTTP200/applicationjavascript seulement, Content-Length valide obligatoire, pas de chunked, encodage absent ouidentity, maximum2097152octets, UTF-8 valide. Lecture bornée avant concaténation ; taille déclarée et octets lus doivent correspondre. Headers dupliqués refusés. Erreurs locales400/403/502 : JSON strict à unique champerror et catégorie fermée, statut cohérent ; autre statut/MIME/redirection ou corps libre refusé. Aucun corps d’erreur n’est restitué.

`patch-interpreter-client.cjs` remplace un unique bloc upstream exact, après le patch d’observation. Le build échoue si ce bloc manque ou apparaît plusieurs fois. L’observation filtrée précède toujours la récupération. Aucun fallback vers `potCtx.fetch` pour l’interpréteur : les autres appels upstream conservent leur comportement existant. Les octets sont remis au même champ interpréteur que précédemment ; l’exécution ultérieure reste dans le conteneur isolé courant.

Le Dockerfile utilise `INTERPRETER_CLIENT=0` par défaut. La cibleclient exige1 et la présence du module ; le Makefile fournit cette valeur. La cible observation par défaut n’installe pas le module client sous `/app/bgutil/server/` ; les sources de test restent présentes dans `/app/bgutil-candidate/`. Aucun changement à la recette active ni remplacement du digestv4 administrateur.

## Diagnostics disponibles avant ACK

Node émet seulement `TARJAMA_INTERPRETER_FETCH=` suivi de `{outcome,category}` fermé. Le runner élimine le stderr brut et accepte au maximum quatre événements normalisés. Le wrapper efface ces événements au début de l’opération, puis les transmet au collecteur dans `interpreter_fetches`.

Catégories : success, client_timeout, denied, invalid_request, busy, quota, timeout, dns_failed, dns_denied, invalid_response, warp_failed, upstream_status, mime_denied, encoding_denied, framing_denied, too_large, tls_failed, transport_failed, request_denied, channel_unavailable. Aucun URL, chemin variable, token, challenge, corpsJS, header libre ou empreinte de ces données.

Quand `interpreter_fetches` existe, le diagnostic collecteur est **version3** ; sinon il conserve **version2** et ses schémas historiques, notamment les échecs survenus avant le client. La télémétrie d’observation reste **version4**, indépendamment de cette version du diagnostic de téléchargement. Le collecteur refuse les champs supplémentaires, types incorrects, catégories libres et clés dupliquées. La télémétrie est produite par le code candidat, pas une attestation indépendante contre du code distant compromis.

Exemple **synthétique** de refus local, vérifié de Node au collecteur :

```json
{"diagnostic_version":3,"category":"provider_failed","provider_available":true,"provider_invoked":true,"token_nonempty":false,"token_supplied":false,"interpreter_fetches":[{"outcome":"failed","category":"quota"}],"outcome":"failed"}
```

Un403local n’est pas présenté comme un403YouTube. Le refus `framing_denied` du récupérateur signalerait sa restriction locale sur le HTTPchunked, dont la compatibilité Google réelle reste inconnue.

Succès : `/outputs/media` non vide et borné plus `/outputs/diagnostic.json` exclusivement créé0600. Échec : JSON normalisé surstderr ; collecter les diagnostics privés avant ACK. Le collecteur conserve les champs existants category, quatre booléensprovider/token, outcome et éventuellement interpreter_hosts. Un échec sans trace valide donne les catégories historiques diagnostic_invalid/collector_failed ; aucun stderr brut n’est livré.

## Vérifications exécutées

**Image cliente : 41 tests réussis en12,834s**, dans l’image finale, `--network none`, lecture seule, capacités supprimées, no-new-privileges, limitesCPU/RAM/PID/fichiers et tmpfs bornés. Aucun socket Docker, secret ni bibliothèque utilisateur monté.

Couverture nouvelle :

- transport injecté : succès, refus/quota/canal indisponible, statut incohérent, redirection, HTML/MIME, erreurJSON libre/extra/dupliquée, taille déclarée/réelle, compression/chunked, header dupliqué, corps tronqué/UTF-8 invalide/vide, reset et flux lent sous délai total ; une seule demande et aucun retry ;
- refus local des URL hors règle avant transport ; bornes1/256/257 ; aucune URL/secrets synthétiques dans stdout/stderr ;
- fixture administrateur réelle sur loopback, avec façade TCP et backendUnix : chemin compilé BgUtils récupère le JS synthétique, pas de fetchGoogle direct ; deux demandes identiques réussissent, troisièmequota, sorry refusé et CONNECTGoogle403 ;
- refusquota traversant le vrai sous-processus Node, runner, wrapper et collecteur, sans perte du motif ;
- patch upstream refusant source modifiée/déjà patchée sans écriture ; schéma de diagnostic fermé et provenance des fixtures.

Les tests existants restent exécutés : vrai directeur du plugin avec token synthétique, disponibilité/version du provider, arguments fixes, environnement sans secrets, limite des streams, timeout/annulation avec terminaison des descendants, cache privé/nettoyage, collecteur et observation filtrée.

**Régression observation : 36 tests réussis en9,938s** ; cinq tests spécifiques au client ignorés, car le module client n’est pas installé dans le répertoire du provider de l’image d’observation. Les challengesbg/th synthétiques s’arrêtent avant fetch. Cette reconstruction d’observation sert seulement à la régression ; elle n’a pas été importée comme remplacement de la v4 approuvée.

Commandes reproductibles :

```sh
make web-bgutil-client-image
make web-bgutil-client-test
make web-bgutil-observation-image
make web-bgutil-observation-test
```

Sur ce VPS sans make système : `web/.cache/make`, mêmes cibles. La commande clienttest démarre et arrête automatiquement la fixture administrateur dans le namespace network-none ; aucun service à installer pour ce test.

Preuves : `web/.cache/interpreter-client-20261003/` : build.log, tests.log, observation-build.log, observation-tests.log, image-inspect.json, import.json, source-sha256.json, qualification-argv.json et extraction du paquet pour revue. Marge après import :14Gio libres sur principal ; aucune purge ni suppression de preuves/données.

## Unique suite administrateur

Cette livraison fournit toute la partie applicative demandée. Regrouper maintenant la revue de cette image et **l’approbation réseau réelle encore nécessaire** : règleth exacte, récupérateur parjob, canal local, jnn-pa.googleapis.com:443 candidat seulement, WARP/TLS/IPpublique épinglée, refusGoogleCONNECT/sorry, sourcesb1MKJ5gHig0 puisSirat et retrait complet. Pas d’approbation d’un artefact absent : les digests ci-dessus sont construits/testés/importés.

Après accord : qualifier le client/collecteur via le vrai courtier avec la fixture, adapter la collecte au schéma de téléchargement2/3, puis confinement réel et un essai audio+vidéo par source selon le contrat batch. Utiliser des instances de récupérateur distinctes parjob, jamais un quota partagé entre pistes ; ne pas relever silencieusement les budgets. Vérifier assemblage/durée/décodage début-milieu-fin/empreintes des seuls médias, garder les diagnostics avant ACK et nettoyer.

Si refus de framing/compression/MIME, identifier cette limitation locale avec catégorie et mesure, sans conclure anti-robot et sans relaxation automatique. Si retour anti-robot ou autre hôte/famille, arrêt avec besoin précis, pas de nouvelle source ni wildcard. Un succès isolé ne garantit pas une résolution durable.

Retour regroupé uniquement : résultats/précision des limites, artefacts/preuves, droits/production inchangés, nettoyage et éventuelle unique décision restante. Aucun créditIA nécessaire, aucune bascule de production autorisée par cette livraison.
