# Consigne administrateur — une itération complète YouTube/BotGuard

Le propriétaire demande explicitement de travailler désormais en **grosses itérations**, afin de ne plus servir d’intermédiaire à chaque sous-étape. Cette consigne regroupe la suite ; elle ne donne pas de permission réseau générale et n’autorise pas une bascule en production.

## Mode de travail à conserver

Regroupe investigation, préparation, tests, corrections et qualifications autorisées dans une même intervention. Une revue technique ou un test synthétique réussi n’est pas, à lui seul, une raison de rendre la main au propriétaire. Prépare les étapes suivantes en parallèle de la revue lorsque leurs travaux hors réseau sont indépendants du résultat.

Ne demande au propriétaire que les décisions qui nécessitent réellement son autorisation, avec **tous les besoins connus regroupés** : candidate concrète, périmètre réseau exact, essais bornés, protections et retour arrière. Ne transforme pas une instruction de regroupement en permission d’élargir un accès.

Lorsqu’une coopération avec Tarjama est nécessaire, utilise un canal entre agents déjà identifié si disponible. Ne crée pas une nouvelle identité administrateur et ne délègue pas des privilèges à un agent applicatif. À défaut de canal direct, fournis une seule demande technique consolidée, avec contrat et résultats complets, plutôt qu’une nouvelle passation pour chaque champ.

## Point de départ concret

Dépôt Tarjama : `/home/codex/projects/tarjama-studio`, branche `web-vps`, commit candidate `aea3117`.

Lire :

- `docs/YOUTUBE_PREFIX_OBSERVATION_V4_20261003.md` : candidate, schéma, tests et image ;
- `/home/codex/.tarjama-youtube-admin-20261001/PREFIX_CLASSIFICATION_REVIEW_20261003.md` : contrat v4 accepté ;
- `/home/codex/.tarjama-youtube-admin-20261001/INTERPRETER_FETCH_REVIEW_20261003.md` : récupérateur, canal, responsabilités et limites ;
- `docs/YOUTUBE_INTERPRETER_FETCH_PROPOSAL_20261003.md` : architecture et critères à qualifier ;
- `docs/YOUTUBE_PREFIX_CLASSIFICATION_REVIEW_20261003.md` : justification upstream et limites.

Image v4 importée :

```text
preview.local/atelier/media@sha256:f1e877927a2b44b056a6d65950b4450b3ba999b756d4f3e30f001e4c4424eaf9
```

Docker ID :

```text
sha256:89ebda8b4d708f97890cac017babe1477a1bbb3835d572fa0e481de612539e5d
```

36 tests hors réseau réussis côté Tarjama. Aucun essai réel v4 ni installation du récupérateur effectué côté Tarjama. La famille th reste `other/prefix_mismatch` pour `google_bg_js_v1`. La reconnaître n’autorise pas sa récupération.

## Intervention regroupée demandée

### 1. Qualifier v4 et observer dans le périmètre déjà autorisé

Vérifier l’image exacte, adapter le collecteur au schéma4 et qualifier une simulation complète avant l’observation limitée permise par la dernière revue administrateur. Maintenir l’arrêt avant fetch. Préserver uniquement les diagnostics filtrés avant ACK, puis vérifier le nettoyage.

Appliquer ces branches sans retour intermédiaire pour un résultat attendu :

- `google_js_bg` canonique, trois segments, suffixe.js, longueur1–256 et alphabet autorisé : proposer la règle positive bg précise pour revue ;
- `google_js_th` avec les mêmes contraintes : proposer `google_th_js_v1`, correspondance complète `/js/th/[A-Za-z0-9_-]{1,256}\.js` ; garder la distinction entre reconnaissance et permission ;
- autre famille, canonicalité invalide, query/fragment, nouvel hôte ou forme hors bornes : aucun essai de préfixe supplémentaire, aucune ouverture. Rassembler le diagnostic et la limite technique dans le retour final.

Aucune branche n’autorise automatiquement une règle réseau. La revue de la règle positive doit relever d’une autorisation existante explicite ; sinon préparer l’approbation concrète et regroupée décrite plus bas.

### 2. Préparer et qualifier tout le récupérateur hors réseau

Ne pas attendre une confirmation de famille pour implémenter/tester les parties génériques avec une liste positive vide. Préparer le récupérateur administré, son isolation par opération, le canal local et les scripts reproductibles d’installation/retrait, conformément au contrat accepté. Garder les fichiers administrateur hors du dépôt applicatif et ne pas modifier la production.

Regrouper la matrice de tests : URL brute/autorité, refus sorry, encodages/dot-segments/slashes/ports, HTTP/JSON strict et clés dupliquées, corps/concurrence/quotas, aucune redirection suivie, aucune fuite Location/cookies/URL, MIME/compression/tailles, DNS public épinglé et refus d’IP privées ou mixtes, TLS négatif, panne WARP et absence de repli, flux lent sous délai absolu, annulation et nettoyage.

Le contrat initial demeure : POST local `/interpreter`, seul champurl, corps8192octets ; octets JS2097152maximum ; délai absolu10s, maximum2demandes identiques/1active/20scumulées par opération, aucun retry service ni cache partagé. Identité d’opération administrée. Aucun CONNECT Google du worker.

Préparer également un **contrat de canal final**, pas une hypothèse : endpoint loopback fixe retenu, comportement HTTP/status/erreurs, limites, quota, lifecycle et manière de l’exposer au profil candidat. L’option façade via le canal existant est acceptée pour préparation, mais doit être qualifiée ; ne pas annoncer qu’elle est déjà disponible.

### 3. Regrouper l’intégration applicative nécessaire

Le client local BgUtils n’existe pas encore. La v4 est strictement un observateur : **ne pas la réutiliser comme candidate de téléchargement**, ni supprimer son arrêt pour contourner ce manque.

Dès le canal stabilisé, fournir à Tarjama en une seule demande son contrat définitif et la fixture de simulation. Le travail applicatif attendu est une image de récupération distincte avec patch upstream vérifié, client local borné, refus d’un fallback Google direct, catégories fermées sans URL/token et tests hors réseau. Réutiliser cette candidate pour tous les essais ultérieurs ; pas de passation séparée pour chaque propriété du canal.

Si un canal direct entre agents est disponible, coordonner cette intégration sans solliciter le propriétaire. Sinon livrer, dans le même retour, tous les éléments qui permettent à Tarjama de produire l’image en une seule itération. Ne pas modifier silencieusement le dépôt applicatif pendant ce travail administrateur.

### 4. Qualification réelle, uniquement si les droits applicables la couvrent

La permission v4 couvre l’observation, pas l’activation du récupérateur. Si une autorisation distincte nécessaire manque, ne pas lancer de fetch : préparer une demande unique portant sur la règle positive constatée, le récupérateur testé, le canal, l’image intégrée et les deux essais ci-dessous. Ne pas envoyer une demande pour chaque sous-étape.

Une fois ces droits effectivement accordés et l’image intégrée qualifiée : vérifier le confinement réel (Google CONNECT refusé au worker, seul récupérateur autorisé, refus des autres profils), puis faire un essai audio+vidéo avec une source courte et un essai Sirat, dans des opérations de qualification distinctes et bornées. Pas d’appelIA, pas d’export/projet utilisateur, pas d’écriture dans la bibliothèque. Respecter les sources autorisées par le contrat courant ; si une source manque, l’ajouter à la même demande regroupée plutôt que la choisir arbitrairement.

Contrôler la présence audio+vidéo, durée, décodage début/milieu/fin et intégrité des médias. Aucun retry en boucle : un essai par source, sauf correction d’un défaut local identifié dans le périmètre autorisé. Réussite isolée : ne pas revendiquer une résolution durable. Échec : diagnostic filtré conservé avant ACK et conclusion sur l’étape exacte, sans supposer la cause côté YouTube.

## Protections permanentes

Production et filtre partagé inchangés. Aucun tunnel Google général, aucun accès sorry, navigateur avec profil utilisateur, cookie/secrets/cache partagés, CA ajoutée, TLS désactivé, repli direct, trace HTTP brute ou empreinte d’URL/challenge. Les secrets administrateur restent côté courtier de confiance. Les permissions réseau nouvelles exigent leur accord explicite ; cette consigne ne remplace pas cet accord.

Constructions/imports sérialisés, marge disque vérifiée ; ne nettoyer que les caches reconstructibles identifiés, jamais données ou preuves. Conserver les IDs immuables et le retour arrière.

## Un seul retour final

Rapporter le point réellement atteint, les artefacts/digests, tests exécutés et non exécutés, diagnostics filtrés, protections/production avant-après, nettoyage et consommation (aucun créditIA prévu).

Résultats acceptables de cette itération :

1. qualification réelle complète autorisée, avec médias vérifiés et procédure de retour ; ou
2. préparation complète au maximum du périmètre autorisé, avec **une unique** demande d’autorisation/contrat contenant tout ce qui manque ; ou
3. blocage externe expliqué par preuves filtrées, sans élargissement aléatoire.

Ne pas rendre la main uniquement pour annoncer un test synthétique, un champ ajouté ou une étape intermédiaire réussie. Ne pas déployer en production : une éventuelle activation métier restera une décision séparée.
