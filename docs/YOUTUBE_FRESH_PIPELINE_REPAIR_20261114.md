# Refus YouTube de la campagne fraîche — 14 novembre2026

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
