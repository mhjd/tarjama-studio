# Seconde reprise privée après échec Qwen ordinal 71

Candidate de qualification uniquement. Le diagnostic communiqué par l'administrateur mentionne une impossibilité d'allouer un emplacement de contexte (`llama decode failed to find a memory slot`), puis un échec de génération audio. Cette phrase est une **observation administrative** ; le code ne prétend pas avoir authentifié ni classifié le diagnostic brut. Il ne l'imprime pas, ne le copie pas dans la base et ne le remplace pas par un diagnostic synthétique.

La migration candidate 024 crée une table d'audit d'une seule reprise supplémentaire. Elle ne doit être appliquée que sur une copie PostgreSQL synthétique distincte et sauvegardée, par le binaire candidat issu de ce commit, après contrôle de toutes les migrations et de la provenance. Ne pas utiliser le script de préparation précédent : il s'arrête volontairement à 023. Aucune migration, image, pod ou worker public n'est activé par cette candidate.

La commande vérifie : base `qualification`, schéma `test_0854aafda71fef1cbda41f5ae1221908`, job synthétique `955d0ec1fa2ba59703cd6d166046e6af`, version et génération du projet, premier export terminé, absence de bail et d'annulation utilisateur, 71 paires de checkpoints acquittés et leurs empreintes, identité des pins historiques et du pin courant. L'opération échouée doit être celle créée par la première reprise explicite de l'ordinal 71. Son reçu mTLS doit encore être `failed`, avec erreur générique `operation failed`, sans sortie et **non acquitté**. Un diagnostic DB déjà présent doit être `unknown` ou `unavailable`, non acquitté et lié au même job distant ; son absence est également acceptée sans création d'une classification. La preuve privée déjà conservée par l'administrateur et le job distant doivent rester disponibles.

Si le pin est retired, une commande distincte le recrée en conservant son identité média et avec une nouvelle clé stable. La reprise crée ensuite une nouvelle identité de tentative transactionnelle, sans modifier l'opération échouée ni son diagnostic. La réconciliation ordinaire ignore explicitement cette ancienne opération : aucun ACK, retrait ou suppression automatique de son diagnostic. Une répétition avec le même identifiant vérifie à nouveau le pin et l'échec non acquitté ; une autre identité est refusée. Le worker utilisera la nouvelle clé pour la seule synthèse 71, les 142 unités précédentes restant inchangées. Aucune reprise automatique supplémentaire n'est autorisée pour cette unité.

## Procédure après revue administrateur, sans lancement Qwen

1. Préserver la copie du dernier banc et son journal, le diagnostic brut, le reçu authentifié et les empreintes ; créer une **autre** copie de qualification. L'administrateur doit s'assurer qu'aucun worker ou réconciliateur n'accède à la copie et que le courtier conserve le diagnostic. Vérifier le reçu `failed` non ACK et l'identité/presence du pin. La cause précise et le correctif du runner sont à qualifier séparément.
2. Construire et qualifier une image privée du binaire correspondant à ce commit ; elle n'existe pas encore. Prévoir ses ressources et appliquer sur la copie uniquement les migrations jusqu'à 024 sous garde d'identité, puis revérifier les 142 fichiers et le premier MP4. Ne pas publier ni modifier le banc ou le volume source.
3. Dans un pod privé limité, réseau mTLS de qualification uniquement, monter la copie des checkpoints en lecture seule sur `/journal/checkpoints`, les secrets mTLS en lecture seule, le DSN loopback de cette copie et les répertoires exigés par `LoadDubbingRuntimeCandidate`. Configurer `APP_MODE=test`, `TARJAMA_DUBBING_WORKER_EXPLICIT=1` et les variables de connexion de qualification. Préparer **une fois** deux identifiants hexadécimaux de 32 caractères, `RETRY_ID` et `PIN_ID`, conservés dans des fichiers privés ; ce sont des identifiants de reprise, pas des identifiants de session. `RETRY_ID` doit différer de la première reprise, `PIN_ID` de tous les pins historiques.
4. Si et seulement si aucun pin du job n'est committed, après les contrôles de place et du courtier, exécuter le nouveau binaire :

```sh
/usr/local/bin/tarjama dubbing-second-repin-qualification --confirmed-private-copy --reviewed-diagnostic-preserved 955d0ec1fa2ba59703cd6d166046e6af "$RETRY_ID" /journal/checkpoints "$PIN_ID"
```

5. Vérifier par mTLS le reçu du pin committed et le fait que le job Qwen précédent reste `failed`, non ACK, diagnostic toujours présent ; puis exécuter :

```sh
/usr/local/bin/tarjama dubbing-second-recovery-qualification --confirmed-private-copy --reviewed-diagnostic-preserved 955d0ec1fa2ba59703cd6d166046e6af "$RETRY_ID" /journal/checkpoints
```

Les deux commandes ne démarrent pas le worker. Une réponse perdue se rejoue avec les mêmes identifiants ; ne pas créer un troisième identifiant ou modifier le diagnostic en base. Vérifier ensuite transaction/audit, anciens fichiers, job `queued`, reçus et absence d'ACK. L'ouverture d'une fenêtre de calcul demande une coordination et une qualification distinctes après le correctif du runner.

## Vérification et limites

Les tests exécutés sur PostgreSQL jetable et courtier HTTP simulé couvrent les 142 checkpoints, version/bail/annulation, échec déjà ACK, répétition du même token et refus d'un token différent, SIGKILL après commit, pin présent ou nouveau pin avec réponses perdues, quarantaine du diagnostic avec ou sans ligne de catégorie, et absence d'ACK après réconciliation. Ils ne prouvent pas l'état réel du reçu, du diagnostic, du pin ni le comportement mTLS ; ces vérifications restent administratives. Aucun Qwen ni worker réel n'a été lancé. La migration 024 et le changement de sélection de clé nécessitent une nouvelle image privée et une revue avant toute utilisation.
