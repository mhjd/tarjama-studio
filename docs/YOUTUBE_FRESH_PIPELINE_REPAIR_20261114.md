# Refus YouTube de la campagne fraîche — 14 novembre2026

## Phase2 — verdict actuel après la preuve HTTP

**Blocage démontré, sans correction de téléchargement validée.** La réponse réelle est un HTTP403 de la voie `googlevideo.com/media`, après TLS vérifié. Aucun refus CONNECT403 n'est observé. La raison de ce refus (jeton, URL signée, session ou réseau) n'est pas établie. Un403CDN ne démontre ni bannissementIP ni redirection anti-robot. Aucun essai supplémentaire, IA, reconstruction du harness ou changement de protection n'a été lancé dans cette phase.

L'essai administrateur avec l'image25bd a échoué en16,027s, remote `0f24107cbe8fc86797fe466dd560a842`. Preuve filtrée : `/mnt/tarjama-context-recovery/codex/YOUTUBE_NETWORK_FINDINGS_20261114.json`; diagnostic SHA256 `c8f97988f5d36d9e7c83d2aae2cf96f6d77dfac72c284967b1880e93f0fb4b69`. Les codes proxy déployés ont été vérifiés par l'administrateur : tunnel opaque après WARP200 et TLS client vérifié. **1essai consommé sur3;2restent**, sans les engager à l'aveugle. Les sections de phase1 plus bas sont historiques; leur manque de preuve HTTP est désormais levé.

### Mise à jour amont examinée et non retenue comme correction du403

Consultation des sources et API officielles GitHub le14novembre : dernière stable yt-dlp2026.10.26, dernière nightly2026.11.04.232659, source `412e7f0a4b0588fe884a02b344ac66a06538475b`. La version installée2026.10.23.233055 correspond à `fa9886678eb65103303c627b8e013f13f8999b41`. Les13commits intermédiaires modifient notamment dépendances, CI et curl-cffi; ils ne corrigent pas les chemins YouTube étudiés. Le seul changement de fichier sous YouTube est un commentaire du manifeste EJS, sans changement de version ni de hashes. [Comparaison officielle complète](https://github.com/yt-dlp/yt-dlp/compare/fa9886678eb65103303c627b8e013f13f8999b41...412e7f0a4b0588fe884a02b344ac66a06538475b), [release nightly](https://github.com/yt-dlp/yt-dlp-nightly-builds/releases/tag/2026.11.04.232659).

Vérification par SHA256, et pas seulement par changelog : les cinq fichiers **réellement installés** `_video.py`, `_base.py`, `pot/utils.py`, `pot/provider.py`, `jsc/provider.py` sont identiques octet pour octet aux sources de cette nightly. Leurs empreintes, la comparaison officielle et les commits épinglés sont dans `web/deploy/qualification/youtube-repair/upstream-review-20261114.json`. curl-cffi n'est pas installé dans l'image; son correctif ne justifie donc pas un essai ici. Une mise à jour générale reste un sujet de maintenance distinct, sans preuve qu'elle corrigerait ce refus.

BgUtils2.0.2 est déjà la dernière release officielle consultée. Le correctif antérieur de challenge cohérent avec la page d'accueil est présent dans le `session_manager.js` effectivement installé (SHA256 `2ef9e9b81333bada801859b0daaa6ec6863cb28b4698f0c6c07175df9878a42b`). Node22.23.4 et EJS0.8.0 sont présents; EJS0.8.0 est aussi la version exigée par la dernière source yt-dlp examinée. **Aucune variation Node/BgUtils/EJS n'est proposée.** [BgUtils2.0.2](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/releases/tag/2.0.2), [prérequis EJS](https://github.com/yt-dlp/yt-dlp/wiki/EJS).

### Liaison GVS, validité et signatures

L'adaptateur effectif utilise `get_webpo_content_binding(request)[0]`, comme le fournisseur script officiel BgUtils2.0.2. Pour TVHTML5_SIMPLY anonyme/GVS, ce helper choisit exactement les visitorData de la requête. Si l'expérience signalée par yt-dlp impose une liaison vidéo, il choisit exactement video_id. Le runner transmet cette valeur et le même innertube_context au script Node, avec le proxy obligatoire et le flag bypass_cache s'il est demandé. Il refuse liaison absente, autre client/contexte, TLS désactivé ou adresse source imposée. Aucun jeton ou identité de remplacement n'a été ajouté. [Adaptateur officiel](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/blob/2.0.2/plugin/yt_dlp_plugins/extractor/getpot_bgutil_script.py), [helper yt-dlp épinglé](https://github.com/yt-dlp/yt-dlp/blob/fa9886678eb65103303c627b8e013f13f8999b41/yt_dlp/extractor/youtube/pot/utils.py).

La gestion officielle BgUtils indexe ses jetons par liaison et retire les entrées expirées avant génération; le wrapper supprime son cache temporaire à la fin. Le runner local ne reçoit vers yt-dlp que poToken, sans transmettre l'expiration. La conformité de ce code ne prouve **ni la liaison effective choisie pendant le refus, ni l'acceptation/validité distante du jeton de cet essai**. Aucun token, visitorData, signature ou URL signée n'est exposé dans les preuves de cette livraison. [Gestion officielle des sessions](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/blob/2.0.2/server/src/session_manager.ts).

Le code yt-dlp épinglé demande le lecteurJS pour TV, résout les challenges s et n lorsqu'ils sont présents, écarte les formats sans solution disponible et ajoute le jeton GVS à l'URL du format. Il s'agit du même code dans la dernière nightly comparée. Le player_js200 prouve la réception de ce fichier, **pas la justesse de sa solution ni l'absence d'expiration/rejet de l'URL finale**. La trace disponible ne donne pas ces faits. Il serait infondé d'arrondir ce manque de preuve en «signature corrigée» ou «token expiré». [Traitement officiel des formats et signatures](https://github.com/yt-dlp/yt-dlp/blob/fa9886678eb65103303c627b8e013f13f8999b41/yt_dlp/extractor/youtube/_video.py).

### Tests passés et livrables

Sept nouveaux tests hors réseau dans **l'image25bd**, UID10002, lecture seule,1CPU/256MiB, sans secret : égalité des cinq sources avec la nightly officielle; prérequis TV/EJS; liaison visitorData; liaison vidéo expérimentale; refus d'identité absente; transmission exacte liaison/contexte/bypass_cache au script (subprocess simulé); refus des variations de transport/client/contexte. Résultat7/7,0,007s. Ces tests ne génèrent aucun jeton et ne prouvent pas la validité d'une signature/CDN. Les8testsHTTP et6testsGo de phase1 restent les résultats antérieurs, sans prétendre les avoir rejoués ici.

Commande reproductible (aucun réseau dans le conteneur), après copie des deux fichiers de revue lisibles sous `phase2-review/` :

```sh
docker run --rm --network none --read-only --user 10002:10002 \
  --cpus 1 --memory 256m --pids-limit 64 --cap-drop ALL \
  --security-opt no-new-privileges --log-driver none \
  --tmpfs /tmp:rw,nosuid,nodev,size=32m \
  --mount type=bind,src=/srv/vps-storage/tts-release-build-20261105/youtube-repair-20261114/phase2-review,dst=/review,readonly \
  --entrypoint /usr/local/yt-dlp/bin/python3 \
  tarjama-media:youtube-observe-20261114 -B /review/test_effective_tv_contract.py -v
```

Test versionné : `web/backend/internal/bgutilcandidate/test_effective_tv_contract.py`. Le conteneur lit le runner installé, pas le runner historique mweb du dépôt. L'image à contrôler avant utilisation demeure **DockerID25bd30fa5cb9edeafe5f2e52e56a3288ebb7876bc7f12fe4afccbf04b290c37a**; aucune nouvelle image n'est présentée comme correction. Le premier lancement de ce test a été refusé par les permissions du nouveau dossier de revue; seules ces permissions jetables ont été corrigées, puis les7tests ont effectivement passé. Un téléchargement de sources publiques raw GitHub trop lent a été arrêté; la comparaison a été obtenue par l'API officielle GitHub, sans exécuter ces sources.

### Blocage et protocole administrateur précis

**Aucun défaut de liaison ou correctif amont pertinent n'est démontré.** Modifier le client, forcer une autre liaison, renouveler arbitrairement les tokens ou reconstruire la même logique n'est donc pas une correction étayée. Aucune nouvelle image ni commande d'essai média n'est livrée pour consommer le deuxième essai sans hypothèse vérifiable.

Dépendance ciblée : si le diagnostic brut du remote0f241 contient encore `TARJAMA_BGUTIL_TRACE`, fournir seulement ses booléens provider_availability_checked/provider_available/provider_invoked/token_nonempty/token_supplied et sa catégorie; ils sont produits par le wrapper mais absents du reçuHTTP filtré reçu ici. Ne transmettre aucun token, paramètre d'URL, header ou contenu d'attestation. Cela peut établir une absence d'invocation/jeton; **cela ne peut pas prouver sa validité distante**. Si ces informations n'ont pas été conservées, les noter indisponibles, sans les reconstruire à partir du403.

L'autre donnée manquante est une preuve privée de cohérence de la liaison et du traitement de l'URL effectivement refusée (liaison requise/choisie concordante, jeton appliqué, expiration future, résultat des challenges s/n si présents). Le reçu actuel n'en dispose pas; le code conforme ne suffit pas. Examiner uniquement d'éventuelles preuves déjà conservées avant de proposer une modification. Cette livraison ne prétend pas qu'un nouveau collecteur résoudrait le refus et n'en installe pas. **Arrêt à ce blocage**, en conservant les deux essais restants; pas de mise à jour aveugle, de token personnel, de changement WARP/TLS/SSRF/proxy ni d'élargissement réseau.

Lorsqu'une correction sera réellement justifiée par ces faits : essai2 vidéo avec image immuable/profil privé et protections identiques; conservation du diagnostic avant ACK; validation décodage/SHA/taille hors secrets. Seulement si vidéo réussie, essai3 audio, puis assemblage vérifié. Si vidéo échoue, arrêt sans brûler l'essai audio. La campagne fraîche complète, avec textes et IA neufs, reste une campagne distincte; le harness n'a pas été reconstruit. Public et ancien échec sont préservés. Reçu exploitable : `/mnt/tarjama-context-recovery/codex/YOUTUBE_CORRECTION_DELIVERY_20261114.json`.

---

## Phase1 — historique avant le nouvel essai HTTP

## Constats et diagnostic

La campagne `da7ad94a46436738efce3c625e27add3` échoue au premier Worker.Once/download, avant toute IA : Groq0/OpenRouter0. Remote `dcb22c4dc53bdf70b053deef70654bb3`, profil `tarjama-download-v1`, exit1/http_403. Diagnostic conservé avant ACK par admin. Le banc échoué reste une preuve d'échec, jamais réparé/rejoué pour le déclarer réussi. Public intact; helper pin restauré.

L'image effective inspectée **sans téléchargement** est Docker ID `sha256:a296dc8b0c6f5d8bf883bf071a67ec6ff6ca964a6535dea58465fad98bee4e93`, tag local `vps-security-media:20261027`, USER10002, entréecollector. Sources extraites sans exécuter le wrapper :

- main.py SHA256 `1afb5dd42a90b1c2f1c82dc3935a5220e93b392c3d1055956eb301d75f8f6504` : player_client=tv_simply;fetch_pot=always;
- runner.py `c17b368b10abf3f707381a0669ba0a92f07cb2a7990b2836cc3b7f0cbe57e845` : accepte tv_simply uniquement, contextegvs, proxyfixe127.0.0.1:18080, TLSvérifié obligatoire;
- getpot_tarjama.py version demandée2.0.2, GVS obligatoire; Node et ses dépendances de l'image sécurité conservés;
- yt-dlp réel `2026.10.23.233055`, RequestDirector.send(self,request) inspecté dans un conteneur networknone, sans appel de fournisseur/token. L'image n'est donc pas un rollbackmweb; les sources historiques mweb du dépôt ne doivent pas remplacer l'image effective.

Inventaire complet de ces petits fichiers et leurs empreintes : `/srv/vps-storage/tts-release-build-20261105/youtube-repair-20261114/effective/inventory.json`. Le conteneur utilisé pour docker cp n'a jamais démarré et a été retiré. L'administrateur a indépendamment déposé les trois sources effectives dans le banc.

**Cause exacte du403 non encore attribuable avec la preuve disponible.** Le diagnostic résume l'exception yt-dlp, sans événement HTTP effectif (`http={}`). Il peut indiquer la réponse associée au téléchargement, mais ne prouve pas à lui seul quel saut l'a refusée. L'absence de journal interpréteur à13:20 ne prouve ni panne ni réussite de cet interpréteur. Le champ `redirection` est une métadonnée de l'exception, pas une réponseHTTP3xx.

Défaut applicatif concret corrigé : safeDownloadDiagnostic recherchait le mot `redirect` dans la ligne JSON `TARJAMA_BGUTIL_TRACE`, y compris la clé `redirection`. Il pouvait ainsi fabriquer un événement de progression `redirect`. Cette ligne n'alimente désormais plus cette heuristique. La catégorie de refus reste préservée. Aucun changement du téléchargement ou assouplissement de protection ne prétend résoudre le403 sans nouvelle preuve.

## Candidate minimale d'observation

Trois modifications seulement dans une image privée dérivée de **l'image effective sécurité** :

1. Nouveau module `network_trace.py`. Décore RequestDirector.send du yt-dlp réellement épinglé (tous backends sélectionnés), observe réponses/HTTPError typed et erreursproxy/TLS, sans modifier les requêtes, exceptions, réponses ni lire leurs corps. Le hook bas niveau http.client observe les vrais CONNECT et les vrais statuts3xx+Location. **Aucun redirect n'est déduit de redirect_loop**.
2. Le patch de main.py exige exactement le SHA effectif ci-dessus et remplace seulement l'entrée `sys.exit(main())` par un contexte d'observation. Le corps du wrapper, tv_simply, GVS, cache, Node/BgUtils, proxy, contraintes, nettoyage, arguments et mécanismes d'attestation restent byte-for-byte identiques. Mauvaise base => build refusé.
3. Binaire Go : corrige l'heuristique fausse et revalide une allowlist additive du traceHTTP (étape, couche, famille de chemin, refus initiaux). Aucun code d'extraction, profil, proxy, filtre, timeout, token ou choix de client modifié.

Trace filtrée : statut100..599, hôte exact public ou famillegooglevideo/ytimg, famille de chemin(webpage/player_api/media/player_js/anti_bot/consent/other), étape enum, coucheyt_dlp/http_client.6derniers événements,2vrais redirects,2premiers refus. Ni query/URL/signature, cookie, attestation, corps, header, token, sous-domaine CDN variable ou texte libre d'erreur. Les erreurs de transport restent catégorisées **sans attribuer un statut403 absent des faits**. Le Go refiltre et borne le tout dans la preuve privée.

## Construction et tests

Le Dockerfile `web/deploy/qualification/youtube-repair/Dockerfile` dérive du taglocal dont l'ID doit être vérifié. Aucun pull ni changement du profil actif. Classic builder offline pour éviter le HEAD registre déjà observé avec BuildKit/digest. Contexte borné : binaire statique et deux petits scripts uniquement, sur l'annexe. Les reçus contiennent sourcecommit/SHA/digest exacts; ne pas utiliser un tag seul pour une qualification.

Tests : huit testsPython **dans l'image effective**, networknone/UID10002/1CPU/256MiB : HTTP403CDN et corps inchangé, flagredirect_loop ne crée aucunredirect, réponse200/requête inchangées, ProxyError sans attribution, vraiCONNECT403, vrai302+Location, bornage/premier refus, patch appliqué seulement au wrapper connu. Go : six tests diagnostiques sans DB, filtrage secrets/bornes et nouvelles couches/étapes; les tests de publication nécessitant PostgreSQL ne sont pas revendiqués ici. Aucune requêteYouTube ou génération de token dans ces tests.

## Protocole administrateur borné (pas exécuté ici)

L'admin possède profils/WARP/exécution et corrèle les traces13:20. **Au maximum trois essais ciblés après son accord opérationnel**, dans l'autorisation propriétaire existante; aucune IA :

1. Essai diagnostic unique vidéo : profil de qualification distinct, même argv `/usr/local/bin/tarjama isolated-tool download https://www.youtube.com/watch?v=YuV8IY-Bgoc video`, image candidate immuable, mêmes réseau/proxyyoutube-interpreter/WARP obligatoire, filtresDNS/IP/TLS/SSRF, quotas1GiB/timeout30min et USER10002. Nouvelle clé, aucun lien au job échoué. Aucun cookie personnel ni fallbackdirect. Ne pas changer le profil public pour cet essai.
2. Avant tout ACK, conserver diagnostic privé borné, digest/taille et statut de l'opération, ainsi que les compteurs/traces de filtre correspondants (famillehôte/statut/étape/catégorie seulement). Si sortie média, vérifier SHA/taille et décodage dans un sandbox sans secrets/réseau. Nettoyer par protocole normal uniquement après conservation des preuves; ne pas ACK l'ancien remotedcb22.
3. Lecture : `connect`403 réel => refus au tunnel observé, à corréler avec le filtre. `response`403 surgooglevideo/media après tunnel autorisé etTLSvalidé => refus HTTP de la voie média, sans l'appeler blocage robot de la pageYouTube. Un3xx+Location réel versanti_bot est une preuve distincte, sans autoriser/suivre/saisir un captcha. `transport_error` sans statut reste inconnu. Des événements RequestDirector seuls ne prouvent pas l'absence d'un rejet du proxy : besoin des traces corrélées.
4. Deuxième essai seulement pour valider une correction ciblée de l'admin justifiée par ces faits; troisième au plus pour audio si la vidéo est validée et le téléchargement complet l'exige. Pas de client/tokens/paramètres essayés au hasard. Si preuve insuffisante ou élargissement de destination nécessaire : arrêt et blocage précis, aucun élargissement global.

Après validation **réelle** téléchargement vidéo+audio/assemblage, nouvelle campagne fraîche avec RUNID/namespace/DB/racines/jetons de scénario neufs. Réutiliser le harness4fafb83 et son driver, pas reconstruire une architecture ni injecter des textes. Pas de génération/traduction/voix antérieure. Conserver l'échecda7ad94a, ses journaux et sa conclusion. Le programme natif fera la campagne sans surveillance d'agent; aucun déploiement public.

## Dépendance restante précise

Il manque un événement HTTP effectif corrélé au verdict du filtre pour déterminer la correction du403. L'agent application n'a ni accès aux logsroot du proxy ni accord opérationnel pour ces essaisbroker au moment de cette livraison. La candidate permet cet essai isolé sans modifier les protections. Elle corrige une cause de diagnostic trompeur, **pas une cause de refus réseau démontrée**. L'administrateur doit fournir le verdict filtré ou exécuter le protocole; pas d'ACK/rejeu de campagne par cet agent.

## Reçu final de candidate

Image locale privée construite hors réseau : `tarjama-media:youtube-observe-20261114`, **Docker ID** `sha256:25bd30fa5cb9edeafe5f2e52e56a3288ebb7876bc7f12fe4afccbf04b290c37a`. Ce nom n'est pas une publication de registre/OCI ni une activation du profil. Binaire embarqué SHA256 `12cad2099db1de601693e1af3c538835e76fd4e35e3dfb360b525c5c6f6256d7`, livré également à `/mnt/tarjama-context-recovery/codex/bin/tarjama-youtube-trace`.

Contrôle dans la candidate UID10002/networknone : Node **v22.23.4**, BgUtils **2.0.2**, yt-dlp **2026.10.23.233055**. Les SHA runner/adapter/download_diagnostics sont exactement ceux de l'image effective; seul le point d'entrée du wrapper est enveloppé. USER/ENTRYPOINT de la base conservés. Les8testsPython sont rejoués en chargeant le module réellement embarqué; les6testsGo passent aussi dans cette image UID10002,1CPU/256MiB, sans réseau et sans secrets. Aucun téléchargement ni token n'a été généré.

Reçu build borné : root minimum **11179544576octets** (>10GiB), annexe minimum **24628805632octets** (>12GiB), arrêt garde=false, sortie0. Pas de pull, prune, remplacement d'image/profil actif, importCRI, activation ou déploiement. Logs et inventaires sous `/srv/vps-storage/tts-release-build-20261105/youtube-repair-20261114/`; reçu administrateur final `/mnt/tarjama-context-recovery/codex/YOUTUBE_REPAIR_DELIVERY_20261114.json`. Les incidents de permissions sur les **montages de tests neufs** ont été corrigés sur leurs copies et le binaire test propre; pas sur les médias, services ou worktrees d'autrui.
