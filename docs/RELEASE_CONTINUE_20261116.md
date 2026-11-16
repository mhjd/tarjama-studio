# Candidate applicative R2 — 16 novembre2026, inactive

## Décision et état de release

**Le binaire4faf ne suffit pas au comportement visé.** Son source embarque translation-v6, lit le même texte pour le visuel et la voix et refuse le courtier40008. Il reste une preuve historique, pas la candidate de cette R2. Aucun ancien binaire, banc, journal ou cache n'est écrasé.

La candidate ci-dessous nécessite un nouveau binaire natif. Elle n'active aucun service et ne remplace aucune image publique. La qualification autonome réelle R2, la vérification externe des deux MP4 et la revue humaine du français/voix restent à réaliser par l'administrateur/propriétaire. Aucun résultat de modèle réel n'est fabriqué par les tests.

Le succès1h précédent depuis les anciens textes reste distinct d'un succès frais depuis URL. Les téléchargements ont été qualifiés séparément : vidéo AV11080p selon le reçu du14novembre; audio15novembre en20,040s,52406271octets, SHA256 `6acf92c184c3500a8ddcafac39648b30b616da89faa5d6c5ec395ec8a87fc38a`,3612,841s, trois points décodés selon admin. L'audio a réussi au premier format251/Opus : **le repli47df n'a toujours pas été exercé sur le réseau réel**. Ces succès ne valent pas transcription/correction/traduction/export/doublage frais.

## Texte affiché et texte de parole

Le canon `prompts/translation.md` et son enveloppe serveur passent à **translation-v7-short-respect-marks**. Ils demandent `(sws)` et `(ra)` pour les marques de respect en incise effectivement présentes, en conservant les personnes visées. Les salutations familières restent des salutations; les explications de formules et invocations autonomes gardent leur sens explicite. Aucun ajout de formule absente. Le prompt de correction, les modèles, outils et limites externes ne changent pas. La synchronisation canon/enveloppe est vérifiée; ces tests ne prouvent pas qu'un modèle suivra toujours la consigne.

Pour les **nouveaux** paragraphes concernés, le snapshot conserve :

- `text` : texte réellement parlé, utilisé par le compteur, Qwen, la subdivision/reprise et Whisper;
- `display_text` : texte visible complet, non transmis comme paroles;
- `speech_policy=respect-annotations-v1` : version explicite de cette projection.

Liste fermée : parenthèses contenant exactement sws/saws/ra ou ﷺ, avec casse, points et espaces tolérés; glyphe ﷺ hors parenthèses. Les autres parenthèses sont conservées, y compris explications, négations, références et prières françaises complètes. Ni le mot Ra ni les sigles hors parenthèses ne sont effacés. Les parenthèses imbriquées/ouvertes sont conservées. Il ne s'agit pas d'une suppression générale des incises.

Les mots de parole alignés doivent correspondre exactement à cette projection; une suppression arbitraire ou une politique inconnue est refusée. Le rendu conserve le français complet et dérive les temps des mots effectivement prononcés. Un segment constitué seulement d'une marque est rattaché, **dans la copie de rendu uniquement**, au voisin parlé de son paragraphe : pas de durée de parole artificielle ni de chevauchement. Tous les IDs sont vérifiés avant regroupement; projet, IDs, timestamps et sauvegardes source restent inchangés. S1 est réutilisé.

Limites explicites : un paragraphe entièrement sans parole, ou une annotation reconnue scindée ambiguëment entre segments, est refusé **avant génération**, avec erreur explicite; pas de texte inventé. Les snapshots anciens sans les deux champs optionnels gardent intégralement leur ancienne sémantique, leurs clés et leurs checkpoints. Aucun backfill, changement de génération/version ou migration métier. Un ancien doublage n'est pas régénéré silencieusement pour adopter cette politique.

## R2 privée : réseau, fraîcheur et preuve

Prévol natif strict : `APP_MODE=test`, namespace `tts-fresh-<runid>`, **VPS_JOBS_URL=https://172.31.250.1:40008** exclusivement. Le40002, HTTP, autre hôte, URL avec userinfo ou suffixe sont refusés. Ce n'est pas une liste d'URL paramétrable et aucun défaut de configuration public n'est changé. Le reçu protégé media-qualification.json doit annoncer le **même40008**, le profil d'export et la bibliothèque privée montés, sans bibliothèque publique. Les contrôles existants continuent à comparer reçu/configuration et à valider TLS/secrets par fichiers.

La R2 exige DB/schema vierges et racines de stockage/checkpoints/contexte/compose/VAD/rendu vides. Elle passe par URL → providers natifs → API/workers natifs, sans insertion de texte ou reprise d'une ancienne voix générée. La référence vocale4482 licenciée est un actif de clonage, pas une ancienne prise synthétisée. Le nouveau run ne reprend aucun ancien cache de traduction ou de synthèse. La version/SHA du prompt sont inscrits dans le rapport; la nouvelle candidate inscrit aussi le courtier privé, la politique de parole, le nombre de paragraphes filtrés, l'empreinte du texte parlé et l'admissionRAM. Aucun texte utilisateur n'est ajouté au rapport expurgé.

Le contrôleur administratif R2, ses secrets, son ordonnanceur et ses scripts ne sont pas modifiés ici. Contrats de configuration/fichiers et sous-commandes restent ceux du harness natif existant. L'admin doit seulement sélectionner le nouveau binaire vérifié, le courtier/reçu40008 et un nouveau run. Prévol puis lancement sous son superviseur natif, sans agent attaché :

```text
<nouveau-binaire> fresh-pipeline-qualification preflight --config-file <fichier-protégé-R2>
<nouveau-binaire> fresh-pipeline-qualification run --config-file <fichier-protégé-R2>
```

Ces commandes ne sont **pas exécutées par l'agent**. Login/UI et relecture humaine ne sont pas qualifiés par la campagne native. READY_FOR_EXTERNAL_VERIFICATION n'est toujours pas PASS; les deux MP4 doivent être décodés dans le sandbox externe sans secret, puis attestés selon le contrat existant. Les bornes externes/reprises et le contrôle financier restent ceux de la campagne14novembre; aucune dépense engagée ici.

## Mémoire et disque : pas de promesse artificielle

Admission vocale abaissée de7,5 à **6GiB**, conformément à l'accord propriétaire. Contrôle critique inchangé **3,5GiB MemAvailable**, mesures périmées/DiskPressure toujours refusées, contrôle pendant traitement toutes2s. Le courtier garde son propre contrôle et Qwen4CPU/4GiB; aucune protection/cgroup modifiée. Le contrôleur natif appelle les unités séquentiellement, jamais deux Qwen de sa propre initiative. L'admin doit confirmer une admission du courtier cohérente : un seuil distant plus haut provoquerait encore l'attente503 ordinaire.

Mesure antérieure ordinal39 à4CPU : pic cgroup4062613504octets (~3,78GiB), nadir hôte4089704448octets (~3,81GiB), seulement~0,31GiB au-dessus du garde. **Ce pic ne mesure pas la baisse de MemAvailable** : pages fichiers/reclaimables et autres agents interviennent. À6GiB l'écart au garde n'est que2,5GiB; le pire cas «4GiB entièrement soustraits» ne tiendrait pas. Les6,7GiB hôte annoncés ne prouvent donc pas une marge durable.6GiB est une admission autorisée, pas une qualification de sûreté de la charge. Si le garde est franchi, arrêt/reprise ordinaire bornée selon l'état, jamais désactivation du garde; le contrôleur frais peut conclure à l'échec de campagne. Une mesure réelle sous supervision admin reste nécessaire.

**Aucun seuil disque diminué.** Root≥10GiB; annexe≥10,25GiB pendant traitement; admission annexe≥10GiB + réserve de phase : média5GiB, voix2GiB, assemblage3GiB. Donc média15GiB, voix12GiB et assemblage13GiB minimum. Le dernier relevé pendant préparation était12604641280octets sur annexe (~11,74GiB), soit environ3,26GiB manquants pour l'admission média. Sans libération/réservation revue côté admin, la R2 attendrait jusqu'à30min puis refuserait. **Ne pas lancer une campagne payante en supposant ce blocage résolu.** VibeProve et les archives n'ont pas été touchés. Le build léger utilise le banc exec2GiB déjà préalloué, pas un nouvel espace.

## Critères restants, release et retour arrière

1. Prévol ressources réelles, identité/reçu40008, quotas et bibliothèque privée; fichiers protégés et montageS1/corpus existants. Réservations administrateur prouvées, pas de hausse silencieuse.
2. R2 fraîche complète avec version/SHA v7, texte parlé distinct, premier MP4 disponible avant/pendant/après le doublage, nouveaux checkpoints et publication durable; arrêt sur erreur nécessitant intervention, pas de réparation pendant campagne.
3. Vérification externe/hash/durée/décodage des deux MP4, puis écoute/relecture humaine des formules, voix/raccords/vitesses/sous-titres. Aucun jugement de naturel général déduit des tests.
4. Cette conférence1h ne qualifie pas le stress2h ni tous les1080p possibles sous la limite1GiB source. Revoir les limites produit affichées et les preuves de charge distinctes avant publication.
5. Les images web/worker de release doivent correspondre au nouveau source et être qualifiées ensemble. Les références de `web/deploy/qualification/derived/release-candidate-inactive.json` et la note5novembre sont **historiques**, pas des images contenant ces changements. Aucune image lourde n'est reconstruite dans la faible marge actuelle. Toute publication reste sur instruction séparée.

Retour arrière : aucune migration SQL nouvelle, projets inchangés, JSON historique identique lorsque les champs optionnels sont absents. Mais un **ancien worker ne sait pas rendre les nouveaux snapshots avec texte parlé filtré** : il comparerait les mots d'alignement au texte affiché. Avant tout rollback, arrêter les nouvelles demandes/unités et préserver les jobs v1 non terminés; garder le worker compatible pour les achever/reprendre, ou préparer leur traitement avec l'admin. Ne pas lancer aveuglément l'ancien worker ni supprimer les checkpoints. Les exports déjà publiés restent des fichiers et la restauration des services/images effectives relève de l'administrateur.

## Validation de cette livraison

Tests ciblés dans une image worker existante et immuable, réseau interdit, UID10001,1CPU/512MiB, sans clés ni DB : whitelist/contre-exemples, JSON ancien identique, projection v1 et refus des altérations, alignement/S1 réel avec annotation seule et timestamps, reprise après réponse perdue sans recalcul, ancien texte non modifié, annulation/troncature adaptatives existantes, budgets externes, refus endpoint/public, mémoire/disque et attestation externe. Modèles simulés uniquement; pas de synthèse/traduction réelle. Le reçu final donne compte/SHA et logs exacts.

Deux limites d'environnement ont été corrigées dans le banc, pas dans les services : make absent (les scripts de synchronisation existants ont été exécutés directement), helperS1 absent au chemin /app sur l'hôte (tests rejoués dans l'image worker existante avec son vrai helper/libass). Les premiers échecs ne sont pas comptés comme PASS. PostgreSQL/API complet avec v7 non exécuté ici : aucune DB Tarjama de test active disponible et aucune nouvelle infrastructure installée; c'est précisément la R2 administrateur à venir. Aucun appel IA, modèle, réseau fournisseur, modification de projet, activation ou déploiement.


## Livraison figée

Source : **2ca48ca4f35abbda2617fe6c87371a3d57259fe3**. Binaire natif statique prêt : `/mnt/tarjama-context-recovery/codex/bin/tarjama-release-r2-2ca48ca`, SHA256 **58253c9676e6e585148cbfbf3260f8ff5d324f7d79a88cd167b64400f4f88223**. L'ancienne copie `tarjama-fresh-pipeline` reste inchangée. Aucune imageDocker/OCI reconstruite ou importée; le binaire peut être copié/monté par admin dans le banc privé avec les actifs S1/corpus déjà qualifiés.

**19tests ciblés PASS, zéro ignoré**, dans l'image worker existante DockerID `sha256:0107421accbee2315fd657fa59f9e23902dcd3c3bb36c34a1239442d83ee2d1c`, sans réseau/DB/clé et sans nouvelle infrastructure. Log `/mnt/tarjama-context-recovery/codex/bin/release-r2-tests-20261116.log`; binaire de tests `studio-release-speech.test` au même endroit. Synchronisation canon/enveloppe PASS par le script existant. La compilation native a pris **33,521s**, sortie0, aucun arrêt de garde : minimum root11203989504octets, annexe15346401280octets, banc1010036736octets libres. Les seuls tests de modèles sont simulés; aucune qualification réelle de la v7 n'est revendiquée.

Les ressources ont évolué pendant la préparation, sans suppression de l'agent. Au relevé final ci-dessous, la marge disque est meilleure que le premier relevé11,74GiB mais reste à confronter au seuil média15GiB avant lancement. Ne pas utiliser les anciens chiffres comme une réservation actuelle.

Les images/inventaires inactifs5novembre ne doivent pas être pris pour cette candidate. La mise en publication de web/worker reste à préparer après R2 et avec le budget nécessaire. Drainer/figer les traductions en cours lors d'un futur changement de version de prompt évite de mélanger des chunks historiques v6 et nouveaux v7; ne pas effacer les anciens chunks. Les anciens jobs gardent volontairement leur métadonnée de prompt et leur texte.

Dernier relevé annexe : **15394426880octets**, déficit pour15GiB : **711700480octets**. Ce relevé est ponctuel; le prévol natif doit relire les métriques après les opérations admin.
