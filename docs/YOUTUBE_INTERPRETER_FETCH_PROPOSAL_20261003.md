# Récupération ciblée de l'interpréteur BotGuard — proposition du 3 octobre

## Fait nouveau et périmètre

Rapport lu :
`/home/codex/.tarjama-youtube-admin-20261001/BGUTILS_REAL_TEST_RESULT_20261002.md`.

L'observation réelle du2octobre a obtenu `www.google.com` en5,135s, sans
récupération/exécution d'interpréteur, génération de token ou essai vidéo.
Le courtier a récupéré l'observation et le nettoyage a été vérifié. Le filtre
temporaire a été retiré, les configurations et profils de production inchangés.

Le nom observé n'identifie **ni le chemin du script ni une visite de/sorry**.
Il ne faut pas interpréter ce résultat comme un nouveau contrôle anti-robot.
Le blocage est celui du contrat : CONNECTwww.google.com:443 ouvre un tunnel TLS,
sans visibilité sur son chemin. Autoriser ce tunnel au worker rendrait/sorry
accessible également. L'autorisation générale de cet hôte reste donc exclue.

Cette page prépare une nouvelle proposition de contrat, **pas une activation**.
Aucun accès réseau ajouté, observation répétée, téléchargement ou token réel.
Le récupérateur décrit ci-dessous n'est pas encore implémenté, construit ou
testé ; les tests listés sont des critères d'acceptation, pas des résultats.

## Proposition retenue : récupérateur HTTPS dédié, pas un tunnel Google

Ajouter au périmètre administrateur candidat un petit service de récupération
de l'interpréteur. Il effectue **lui-même** la requête HTTPS avec son propre
client TLS, contrôle le chemin avant la requête et retourne les octets du script.
Il ne propose ni CONNECT, ni proxy générique, ni accès à un navigateur.

Le worker Node reste sans CONNECT verswww.google.com. Son filtre existant continue
à refuser cet hôte. Il peut seulement demander au récupérateur l'interpréteur
désigné par le challenge, au travers d'un canal local dédié et borné, puis utiliser
le script reçu dans le conteneur isolé actuel. Le récupérateur n'exécute jamais
ce script. Il ne reçoit ni token, cookie utilisateur, secret applicatif ou
content-binding, et ne collecte pas le challenge entier.

Il ne s'agit pas d'intercepter le TLS de Node ou d'installer une CA : le client
HTTPS du récupérateur vérifie normalement le certificat Google. La frontière
de sécurité est la séparation de ce service administré et du worker qui exécute
le JavaScript distant. Une vérification d'URL ajoutée dans Node seule ne suffit
pas à maintenir l'interdiction réseau.

## Autorités et contrôle d'URL

Deux contrôles cumulatifs :

1. Le récupérateur ne peut joindre que l'origine exacte
   `https://www.google.com:443`, via un relais/WARP réservé à ce service.
   Le worker ne possède ni ce relais ni sa socket. Aucun changement de la liste
   du filtre partagé Tarjama. Les droits éventuels à jnn-pa.googleapis.com pour
   la génération de token sont une règle distincte du futur test complet.
2. Le récupérateur n'accepte qu'un GET sur des chemins d'interpréteur approuvés
   dans sa configuration administrée. **La liste initiale reste vide** tant que
   la classe de chemin n'a pas été observée et le contrat revu. Aucun chemin
   observé n'est ajouté automatiquement.

Le profil doit privilégier une grammaire de chemin précise et révisée, plutôt
qu'un simple test « finit par.js » ou une exclusion de/sorry. Un préfixe comme
`/js/bg/` pourrait être candidat à la revue s'il est effectivement observé ;
**ce rapport ne prouve pas qu'il s'agit du chemin réel**. Ne pas l'activer sur
cette seule hypothèse. À défaut de grammaire défendable, autoriser seulement
l'URL sans query prévalidée pour l'opération, et arrêter si elle change.

Le service revalide chaque demande indépendante du contrôle Node :

- URL HTTPS absolue, autorité exactementwww.google.com, sans userinfo ni port
  explicite ; longueur bornée et caractères ASCII ;
- chemin canonique selon la grammaire approuvée ; rejeter les dot-segments,
  backslashes, slashs répétés et encodages pour éviter une divergence entre
  parseur de validation et URL effectivement envoyée ;
- aucune query ni fragment dans la proposition initiale. Si l'observation montre
  un besoin de query, revoir les noms/valeurs nécessaires avant tout ajout ;
- /sorry et toute sous-route refusés, ainsi que toute route hors liste positive.
  Aucune règle « tous les chemins sauf/sorry » ;
- envoi de l'URL validée sans normalisation ultérieure différente, méthode GET
  seule, aucun header, cookie, autorisation ou proxy fourni par le worker ;
- **aucune redirection suivie**, y compris vers le même hôte. Un302 vers/sorry
  provoque un échec ; ne pas contacter la cible et ne pas restituer Location.

Le code doit contrôler l'origine et le chemin avant toute résolution ou requête.
Le relais conserve résolution DNS bornée, vérification de toutes les IP publiques,
épinglage de l'IP vers WARP et absence de repli direct. Le récupérateur conserve
TLS/SNIwww.google.com et vérification du certificat. Il n'accepte aucune IP
littérale, aucune désactivation TLS, aucun proxy ambiant.

L'accès réseau de ce service lui permet techniquement d'émettre un GET vers
Google : le confinement par chemin repose sur son code administré qui ne charge
pas de code distant, et non sur la seule règle CONNECT du relais. Il faut revoir
et qualifier cette petite surface. Ne pas prétendre qu'une règle réseau de
couche transport applique elle-même la restriction/sorry.

## Canal local et limites proposées

Service et socket Unix dans un parent privé, code/config administrés, réservés
au seul sidecar candidat. Pas de montage de la socket dans le worker Node.
Le sidecar expose au worker un endpoint HTTP loopback dédié, **sans accepter
CONNECT**, et transmet uniquement les demandes typées au récupérateur. Aucun
port hôte/public, aucune possibilité de demander une socket, un fichier ou
une destination libre. Une autre implémentation de canal est possible si elle
maintient cette séparation et est qualifiée.

Exemple de demande interne bornée, à définir dans le contrat :
`POST /interpreter` avec un seul champURL, maximum8Kio. Cette URL est transmise
en mémoire pour la validation ; **elle n'est jamais loggée ou exportée dans les
preuves**. Aucun challenge/argv/body brut ni empreinte d'URL. Le sidecar/service
rejette clés supplémentaires, mauvais types, autres méthodes et autres routes.

Réponse de succès : corps JavaScript uniquement, taille maximale proposée2Mio,
pas de headers Google, Location, Set-Cookie ou URL retournée. Statut externe200
seul, type MIME JavaScript issu d'une liste définie ; texteHTML ou mauvais MIME
refusé. Le MIME est un contrôle de format, pas une preuve que le script est sûr.
Erreur : catégorie fixe sans exception libre, corps Google ou détails sensibles.

Limites initiales à qualifier : une requête active par opération, maximum deux
requêtes identiques dans l'opération (les pistes vidéo et audio peuvent solliciter
le provider séparément), timeout total10s couvrant DNS/CONNECT/TLS/lecture,
20s cumulées maximum pour la récupération. Pas de retry automatique du service,
pas de cache disque partagé. Les octets peuvent être réutilisés en mémoire dans
la seule opération ; libération à sa fin/annulation. Le token conserve son timeout
provider20s : si le budget est insuffisant, rapporter la mesure, ne pas relever
silencieusement les limites.

Le service ne reçoit aucune donnée projet et n'écrit jamais dans la bibliothèque
ou les volumes Tarjama. Le conteneur Node conserve UID, rootfs readonly, capacités,
seccomp/AppArmor, RAM/PID/tmpfs, cache privé et absence de secrets actuels.

## Observation filtrée préalable et intégration candidate

Faire évoluer l'observateur existant pour produire uniquement :

```json
{"interpreter_host":"www.google.com","path_class":"interpreter_script_candidate","query_present":false,"fragment_present":false}
```

Cet exemple est une **proposition de schéma, pas un résultat réel**.
Classes fixes : interpreter_script_candidate (grammaire explicitement désignée
pour la revue), anti_bot (/sorry), other. Encodage ambigu ou URL non canonique
doit donner other/échec ; ne jamais transformer un nom de chemin en catégorie
libre. Les booléens indiquent seulement la présence, sans noms/valeurs de query.
Ni URL complète, chemin variable, challenge, corps ou empreinte de ces éléments.
La classe candidate n'autorise pas automatiquement la récupération.

Conserver l'arrêt de l'observation avant fetch, sans token/média. L'intégration
ultérieure remplace uniquement la récupération de l'interpréteur dans le script
BgUtils épinglé par ce client local ; aucun fallback vers son fetchGoogle direct.
Les requêtes YouTube et GenerateIT conservent leur chemin actuel filtré.
Le code téléchargé reste non fiable et s'exécute seulement dans le worker isolé.
Une modification de source upstream doit continuer à faire échouer le patch
si le point d'insertion attendu ne correspond plus exactement.

## Qualifications nécessaires, à regrouper

Avant toute installation/accès supplémentaire : revue administrateur du contrat
du récupérateur, du schéma d'observation et de la grammaire proposée. Le test du
2octobre a explicitement arrêté cette évolution ; ne pas le relancer implicitement
sous l'ancienne autorisation de CONNECT.

Après revue, préparer une image candidate et regrouper la qualification :

- fixtures URL : origine correcte/incorrecte, /sorry et sous-routes, userinfo,
  IP/ports, query/fragment, dot-segments, encodages simples/doubles, backslashes,
  slashs répétés, chemins hors liste ; aucune requête réseau pour les refus ;
- endpoint local : refus CONNECT/autres méthodes/routes, parseur strict,
  limite de corps/concurrence, erreurs sans fuite de marqueurs synthétiques ;
- transports simulés :302Google vers/sorry ou une autre origine refusé sans
  seconde requête ; DNS privé/mixte, panne WARP, TLS invalide, réponse trop
  volumineuse, timeout et HTML/MIME invalide ; aucun repli ;
- frontière réelle : CONNECTGoogle toujours403 depuis le worker ; seul le
  récupérateur utilise son relais ; refus depuis les autres profils ; arrêt
  et nettoyage sur timeout/annulation ;
- intégration BgUtils et courtier en simulation : script fourni localement,
  pas de fetchGoogle direct, collecte des seuls diagnostics filtrés avant ACK.

Puis une observation externe de classe de chemin, revue du résultat et un
essai réel audio+vidéo uniquement si le contrat approuvé couvre la classe obtenue.
Si other, query nécessaire ou nouvel hôte, arrêter avec le besoin précis.
L'interdiction/sorry reste en place même en cas de redirection anti-robot.

## Message administrateur

Je propose un récupérateur HTTPS administré dédié à l'interpréteur, qui contrôle
une liste positive de chemins, refuse toute redirection et remet uniquement le
script à Node. Aucun CONNECTGoogle n'est accordé au worker. Le service valide
l'URL reçue sans la logger, utilise TLS vérifié/DNS public épinglé/WARP et reste
séparé du code JavaScript distant. La restriction de chemin est appliquée par
ce client administré, pas par un tunnel CONNECT aveugle.

Merci de revoir ce contrat et le schéma d'observation filtrée avant installation.
Le chemin réel est inconnu : l'observation suivante doit rester sans fetch/token,
et la liste autorisée reste vide jusqu'à cette revue. Aucun accès supplémentaire,
réessai ou téléchargement n'a été lancé côté Tarjama.
