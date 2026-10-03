# Candidate d'observation du chemin BotGuard — 3 octobre 2026

Revue appliquée :
`/home/codex/.tarjama-youtube-admin-20261001/INTERPRETER_FETCH_REVIEW_20261003.md`.

**Candidate construite et importée,30tests hors réseau PASS.** Aucun profil,
service, filtre ou recette active modifié ; aucun téléchargement, token réel ou
observation réseau lancé. Le récupérateur HTTPS reste à préparer côté administrateur
selon la revue ; aucun client de récupération locale n'est activé dans cette image.

## Image immuable

Référence importée :
`preview.local/atelier/media@sha256:f0c4668511053fe364b035141c4a28b6bffd80e68f220b68e8ee80f8fac423ca`.

Docker ID :
`sha256:5f5f4e0a1cccec7b922b51fc1ad22f2fdcd3f24d4b1437de5256db4cb4a6a659`.

Tag de préparation : `tarjama-media:bgutil-observation-20261003`.
Target Docker : `bgutil-observation` dans `web/deploy/Dockerfile.bgutil-candidate`.
Linuxamd64, UID/GID10002:10002, aucun VOLUME ni argument CMD implicite.
Entrypoint d'observation seule :

```
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-observe.py
```

Aucun argument accepté. Les utilitaires de la base et les fixtures de régression
restent embarqués ; ils ne sont pas supprimés comme frontière de sécurité.
Le futur profil administrateur doit imposer la commande fixe d'observation,
ses montages et son réseau. Ne pas utiliser l'ancien téléchargement Go ni le
collecteur de médias pour ce profil.

Base et dépendances restent épinglées comme dans les candidates précédentes :
yt-dlp2026.09.27.232945, Node22.23.2, BgUtils2.0.0 depuis le commit/archive revus,
bgutils-js4.0.3, lockfile et installation nativecanvas déclarés dans
[la première passation](YOUTUBE_BGUTIL_CANDIDATE_20261001.md).
Cette candidate conserve les patches ESM et l'arrêt avant fetch déjà testés dans
[la candidate d'observation précédente](YOUTUBE_BGUTIL_OBSERVATION_20261001.md).

## Schéma et classification

Exemple **synthétique**, pas une observation réelle :

```json
{"diagnostic_version":2,"operation":"interpreter_host_observation","outcome":"observed","interpreter_host":"www.google.com","path_class":"interpreter_script_candidate","grammar_id":"google_bg_js_v1","query_present":false,"fragment_present":false}
```

Output unique : `/outputs/observation.json`, mode0600, création exclusive sans
suivre de symlink, taille bornée par ce schéma à moins de4096octets.
En erreur : code non nul, uniquement le diagnostic fixe d'échec sur stderr.
Le profil de qualification doit déclarer cet output, sa limite et adapter le
validateur du courtier de test à **diagnostic_version2**, avant collecte/ACK.
Le schéma version1 qui ne contenait que le nom d'hôte est supersédé ici.

Le classifier inspecte la **chaîne brute**, sans employer URL() pour normaliser
un chemin avant reconnaissance. Grammaire `google_bg_js_v1`, autorité exacte
`https://www.google.com`, port implicite, ASCII sans contrôle/espace :

| Classe | Reconnaissance |
|---|---|
| interpreter_script_candidate | Chemin `/js/bg/[A-Za-z0-9_-]{1,256}\.js`, correspondance complète |
| anti_bot | Chemin `/sorry` ou sous-route `/sorry/…`, URL canonique |
| other | Autre origine/chemin ou chaîne non canonique |

Tout `%`, backslash, dot-segment, slash répété, query ou fragment entraîne
`other`. Les booléens détectent aussi une query ou un fragment **vide** ; un `?`
situé après `#` appartient au fragment et ne crée pas une query. Aucun query,
fragment, chemin variable, challenge, body ou empreinte de ces éléments n'est
restitué. Une URL/sorry non canonique peut donc être classéeother : les deux
classes interdisent la récupération, et le filtre transport reste inchangé.

Le nom DNS est normalisé comme précédemment, mais une autorité brute en casse
différente dewww.google.com n'est pas transformée en correspondance de grammaire.
Les autorités sans nom DNS valide ne produisent pas d'observation exploitable.
Les flags sont renseignés même lorsque la classe estother.

Le schéma Node interne est revalidé par Python : version2 de type entier,
ensemble exact des champs, enum de classe fermée, identifiant de grammaire fixe,
booléens stricts, nom DNS valide. Champs supplémentaires et clés JSON dupliquées
refusés. Les classes script/anti_bot ne peuvent être revendiquées pour un autre
hôte ou avec query/fragment. Un artefact requiert exactement une observation
distincte valide ; erreurs libres et flux bruts restent supprimés.

La classecandidate est une **mesure d'une hypothèse**, pas une autorisation de
chemin ni la preuve d'un téléchargement. Seul l'hôtewww.google.com a été observé
réellement par l'administrateur le2octobre ; son chemin reste inconnu aujourd'hui.
La liste de récupération autorisée reste vide jusqu'à observation/revue.

## Qualification hors réseau

Les30tests passent en7,990s dans l'image finale avec network-none/read-only,
UID10002, capacitésALL retirées, NNP,2CPU/1536Mio RAM/swap identique,128PID,
nofile128/core0, tmpfs/tmp16Mio,/job16Mio,/outputs1152Mio nosuid/nodev/noexec.
Aucun secret, donnée applicative ou socket monté.

Les28tests antérieurs continuent de passer : provider/script épinglés, proxy,
environnement/cache, capture sans fuite, timeout/annulation imbriquée, collecteur,
transport d'observation limité, vrai chemin compilé ESM et arrêt avant fetch.
Deux tests supplémentaires couvrent :

- matrice de32URL synthétiques : bornes de1/256/257caractères, caractères admis,
  chemins voisins, /sorry, query/fragment vides ou avec marqueurs, origine,
  userinfo/ports/IP, dot-segments, encodages simples/doubles, backslash,
  slashs répétés, Unicode et espaces/contrôles ;
- validation de schéma et rejet de champs extra, version/type erronés, grammaire
  ou classe libres, flags mal typés, combinaisons incohérentes, hôte incorrect
  et clés dupliquées.

Le test du chemin JavaScript compilé utilise désormais un faux challenge avec
une URLgoogle_bg_js_v1 contenant un marqueur synthétique dans son identifiant.
Il vérifie une seule requête simulée à la page, aucun fetchinterpréteur, sortie
sans ce marqueur et capture de la classification par le parserPython réel.
Les utilitaires de test ne constituent pas une opération autorisée de média.

Commandes reproductibles sans activation :

```
make web-bgutil-observation-image
make web-bgutil-observation-test
```

Preuves : `web/.cache/bgutil-path-observation-20261003/` :
observation-build.log, observation-tests.log, image-inspect.json, import.json,
source-sha256.json. Les logs build.log/tests.log concernent la construction
intermédiaire du target complet ; la référence livrée ci-dessus est celle du
targetobservation final. Aucun état/secret/preuve privée administrateur importé.

## Passation administrateur

La candidate d'observation seule applique la reconnaissance `google_bg_js_v1`
sur chaîne brute et le schémav2 fermé, avec30tests hors réseau réussis.
Utiliser le digestf0c46685… et la commande fixe sans arguments ci-dessus.
Adapter le validateur d'output de votre qualification au nouveau schéma et
qualifier la collecte en simulation avant une éventuelle observation externe.

Aucun nouveau canal de récupération n'est déclaré disponible. Le récupérateur,
l'identité/quota par job, la façade éventuelle sur le canal actuel et leurs tests
HTTP/DNS/TLS/délai absolu restent à préparer côté administrateur suivant
INTERPRETER_FETCH_REVIEW_20261003.md. Le remplacement ciblé du fetch dans Node
sera une candidate suivante après définition de ce canal, sans fallbackGoogle.

Aucune observation réelle ne doit être déclenchée implicitement par cette
livraison. Après l'accord applicable, observer uniquement la classe/flags,
sans fetch/token/média. Other, nouvel hôte, query ou fragment : arrêter sans
élargissement automatique. Le profil de production et le refus CONNECTGoogle
demeurent inchangés ; la récupération ciblée ne sera pas activée par cette image.
