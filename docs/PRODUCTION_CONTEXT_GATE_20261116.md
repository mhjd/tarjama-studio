# Gate production du découpage adaptatif — candidate inactive

Le code 2ca réservait le découpage adaptatif à APP_MODE=test dans le loader et dans la factory du worker. Cette correction autorise le même adaptateur qualifié en production sous activation explicite, sans lancer de service, modifier de profil courtier ou activer l'API. Aucun nouveau drapeau.

## Contrat strict

Les deux points d'entrée appellent le même validateur, y compris si un appelant construit directement DubbingRuntimeCandidate :

- APP_MODE doit être explicitement test ou production. Une valeur absente ne peut pas contourner le défaut production du chargeur général.
- En production, TARJAMA_DUBBING_WORKER_EXPLICIT=1 **et** TARJAMA_DUBBING_RELEASE_ENABLED=1 sont requis. Ce dernier indicateur est celui existant de release, absent/0 par défaut. La présence de la seule commande worker ne suffit pas.
- Le profil, SafePinRetirement et CancelByKey sont explicitement configurés en production ; le découpage adaptatif exige exactement `tarjama-tts-qwen-4cpu-v1` et le runner SHA256 `5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5`.
- Pour ce chemin adaptatif en production, seuls les transports privés déjà qualifiés sont admis : `https://10.42.0.1:40007` exclusivement, ou le socket mTLS fixe `/run/vps-tts-relay/proxy.sock` sans URL. Pas d'autre port, hôte, HTTP, userinfo, suffixe ou socket libre. Un futur endpoint permanent différent devra faire l'objet d'une revue ciblée ; il n'est pas implicitement autorisé.
- Les contrôles existants des répertoires et des **deux** remises RO restent actifs. La factory relit les fichiers token/CA/certificat/clé et conserve TLS/mTLS, vérification du serveur et interdiction de redirections. Aucune option insecure, aucune identité embarquée.

Le chemin test conserve l'absence de dépendance à l'activation de release et les transports privés existants ; il conserve ses contraintes de runner et de profil qualifiés. Les scripts administrateur, paramètres R2, budgets mémoire/disque, recettes de modèles, génération, sauvegardes et checkpoints ne changent pas. Le helper interne de câblage n'est appelé en production que par la factory validée.

L'activation de release dans la configuration de ce worker ne démarre pas l'API ni aucun modèle. Le worker, ses montages, son identité permanente, ses destinations réseau et la publication publique restent des décisions d'administration séparées. En particulier, le broker média R2 `https://172.31.250.1:40008` n'est pas le broker de doublage `https://10.42.0.1:40007` ; les deux contrats ne sont pas confondus.

## Tests réellement exécutés

35 tests principaux, 68 résultats avec sous-tests, PASS et zéro skip dans un conteneur RO, réseau NONE, 2 CPU/1 Gio. Sélection : gates loader/factory, opt-in production, modes absents/inconnus, profil/SHA/transports refusés, parité du mode test, remises RW refusées, fichiers mTLS absents ou clé invalide refusés, construction positive avec certificat synthétique et remises RO. Cette construction ne consulte aucune DB et n'appelle ni Once ni fournisseur. Les tests existants de rechargement d'identité font leur handshake uniquement en loopback synthétique.

Régressions contextuelles exécutées dans la même sélection : compteur et cache/ACK simulés, budget, subdivision et conservation du texte, WAV/PCM, annulation, absence de troncature et distinction des diagnostics ; contrat R2 d'endpoint privé et gardes mémoire/disque. Aucun modèle ou clé réelle. Un premier passage de développement est conservé séparément ; sa sélection trop large incluait un ancien test PostgreSQL ignoré. La sélection finale ci-dessus ne prétend pas exécuter cette régression DB.

Les 2 tests SQL corrigés pour 028 ont déjà passé dans 036f91b et les 107 scénarios UI ont été validés dans c72487a (rapports séparés). Aucune migration nouvelle, aucun besoin de rejouer la suite navigateur pour cette modification Go seule.

## Artefact et point d'arrêt

Le reçu privé `PRODUCTION_CONTEXT_GATE_DELIVERY_20261116.json` dans le banc `/mnt/tarjama-context-recovery/codex/` donne le commit Go final, le SHA du binaire statique, les outils, logs et gardes de compilation. Ce binaire doit remplacer 58253c dans la prochaine couche candidate administrateur avant R2 ; aucune image n'est construite ou importée ici.

Frontend : arbre inchangé `0778fcd458bbc279e93460f5975bc6414f9070b4`, dist construit depuis **2ca48ca**, manifeste SHA256 `d365f6b934d0cae3b6d1dca32dbf7e2938304de392789b525ea16087663283dc`. Sa source de build est conservée séparément du commit Go final ; aucun rebuild frontend.

Avant le calcul payant : administrateur dérive les images avec ce seul nouveau binaire, vérifie sa présence/hash, répète prévol et migration sur la copie privée R2 avec le binaire exact, puis ouvre sa gate selon le budget autorisé. Cette livraison ne vaut pas réussite du parcours frais R2, du rendu 2 h, ni activation publique. Aucun service n'a été touché, aucune migration ou reprise exécutée.
