# Haiku 4.5 face au Luna actuellement en production — 8 octobre 2026

**Je recommande de conserver GPT-6 Luna medium pour Tarjama.** Sur ce test,
Haiku 4.5 produit un français moins naturel et plusieurs erreurs de sens ou
alignement. Activer son raisonnement améliore certains passages, mais ne rend
pas ses sorties conformes au contrat actuel. Luna conserve aussi des erreurs :
ces résultats ne justifient pas une publication sans relecture.

Aucun modèle, prompt, projet utilisateur ou déploiement de production modifié.

## Protocole

Neuf générations OpenRouter, une par condition et par bloc, sans retry ni
réparation acceptée. Modèles exacts : `openai/gpt-6-luna` avec `medium`, puis
`anthropic/claude-haiku-4.5` par défaut et avec `medium`. Les réponses retournent
bien ces identifiants. Haiku par défaut déclare zéro token de raisonnement ;
Haiku medium en déclare 17 815 sur les trois générations ; Luna en déclare 1 380.

Vraies fonctions de Tarjama : `TextChunks`, `TextChunkContext`,
`textWithResearch`, moteur Parallel, corpus local Quran et `ValidateText`.
Prompt inchangé `translation-parallel-v5-quran-only`. Les requêtes initiales
partagent exactement les mêmes instructions et sources pour un même bloc.
La limite actuelle est de 10 minutes, 300 segments ou 32 000 octets arabes,
avec deux segments voisins de part et d'autre lorsque disponibles. Plafond de
sortie existant de 32 768 tokens, six requêtes maximum et cinq minutes par
génération. Le benchmark n'exécute pas les reprises/splits du worker après
réponse invalide : il compare des premières tentatives aux limites réelles.

Trois blocs, 529 segments, environ 25 min 38 s par configuration :

- corpus historique religieux de 15 min 40,7 s : 259 puis 125 segments ;
- premier bloc de Sirat : 145 segments, 00:00.680–09:57.760.

Les corpus sont déjà connus de nos anciens tests : pas de jeu tenu à l'écart,
pas de relecteur humain indépendant ni de notation scientifique normalisée.
J'ai relu les 529 positions source et les traductions des trois configurations.
Les sorties Haiku sont consultées après extraction diagnostique du JSON entre
leurs balises ; elles restent rejetées, sans créer de livrable réparé. Aucun
nouvel audio/transcription, correction arabe, export ou test utilisateur.

## Coût, réception et vitesse

| Configuration | Sorties acceptées | Coût des 3 essais | Coût ramené à 1 h de source | Temps des 3 générations |
|---|---:|---:|---:|---:|
| Luna medium actuel | 3/3 | 0,09442 $ | 0,221 $/h | 151 s |
| Haiku 4.5 par défaut | 0/3 | 0,14766 $ | 0,346 $/h | 194 s |
| Haiku 4.5 medium | 0/3 | 0,31808 $ | 0,745 $/h | 376 s |

**Total rapporté : 0,560156345 $.** Tous les appels ont une réponse et un coût
rapporté. Ce sont les coûts `usage.cost`, cache, raisonnement et recherches
facturées compris, hors transcription/correction/export/infrastructure et
éventuels frais de recharge. Les coûts Haiku sont ceux de tentatives rejetées,
**pas le prix d'une heure de sous-titres utilisables**. Une seule génération
par condition ne démontre pas un taux de fiabilité général.

Latence comparable : premier corps de requête envoyé → dernier corps de réponse
reçu. Pas de file d'attente, téléchargement, transcription ou rendu. L'extrapolation
par heure dépend de la densité du discours et des recherches déclenchées.

### Effet des recherches

Le premier bloc Luna déclenche neuf recherches web déclarées par OpenRouter,
alors que ses appels locaux Quran sont invalides. Le supplément facturé dans
cette réponse est 0,076 $, soit l'essentiel du coût Luna de la campagne. La
borne demandée `max_tool_calls=4` n'a donc pas suffi à limiter à quatre les
recherches déclarées pour cette requête serveur. Haiku medium rapporte 0,015 $
de supplément au-delà du coût d'inférence ; Haiku défaut n'en rapporte pas.
Les métadonnées de certains autres appels omettent le compteur d'outils :
l'absence de compteur ne prouve pas l'absence de recherches.

En isolant `cost_details.upstream_inference_cost`, l'estimation d'inférence
seule est **0,043 $/h pour Luna**, 0,346 $/h pour Haiku défaut et 0,710 $/h pour
Haiku medium. Ne pas présenter le premier chiffre comme le coût total actuellement
observé dans Tarjama. Les tarifs affichés sont 0,10/0,50 $ par million de tokens
entrée/sortie pour Luna, contre 1/5 $ pour Haiku, d'après le catalogue conservé
et la [fiche OpenRouter Haiku](https://openrouter.ai/anthropic/claude-haiku-4.5).
Les prix unitaires ne suffisent pas à prédire le prix d'une heure.

## Résultats linguistiques et format

**Luna produit généralement le meilleur français pour les sous-titres.**
Haiku est souvent plus littéral et comporte des fautes de français manifestes :
« sans Le ressembler », « a été descend », « une seule atome », « égorg-t-il ».
Le raisonnement ne suffit pas à éliminer ces défauts dans les réponses observées.

Exemples où Haiku perd :

- ID 1, `حجّر واسعًا وضيّق كبيرًا` : Haiku défaut écrit « élargir ce qui est
  étroit », une inversion. Luna écrit « réduire considérablement le champ ».
  Haiku medium supprime l'inversion mais ajoute « mettre de côté l'essentiel ».
- ID 101, `شرفه` : Haiku défaut écrit « honni » au lieu d'honoré/distingué.
  Luna et Haiku medium évitent ce contresens.
- ID 252, `بيدي` : Haiku défaut écrit « Ma Main » au lieu de « Mes deux mains ».
- Sur Sirat, position 111, `فيعضلها` : Luna précise « empêcher de se remarier » ;
  Haiku défaut écrit seulement « frustrer ». Medium améliore en « retenir contre
  leur gré », mais reste moins explicite dans ce contexte.

**Le principal défaut de Haiku medium est l'alignement** : sur le premier bloc,
les traductions se décalent à partir des IDs 193–195 et le décalage se poursuit
jusqu'à la fin. Exemple : ID 249 traduit le fragment de l'œil attendu à 250,
et non celui du visage à 249. Les IDs existent et sont dans l'ordre : une simple
validation des IDs ne détecterait pas cette association aux mauvais timecodes.
C'est un défaut propagé, pas des dizaines de contresens indépendants.

**Haiku réussit toutefois mieux certains passages** : ID 332 `علمك` est
correctement « ta science » dans ses deux configurations, alors que Luna écrit
« son propre savoir ». Haiku défaut garde aussi « remarque concernant la parole
du cheikh » à 365, là où Luna attribue à tort la remarque au cheikh lui-même.
Les trois configurations omettent « à Lui » dans `آتيه` aux IDs 378–379.

Luna laisse aussi un artefact `»},{` dans le texte de 335, bien que l'enveloppe
JSON soit acceptée, et déplace quelques fragments adjacents sur Sirat. Son
français plus fluide ne constitue pas une garantie d'exactitude.

**Les six sorties Haiku restent rejetées par l'intégration actuelle**, car elles
contiennent des balises Markdown et parfois une introduction hors JSON, malgré
le schéma strict et les instructions. Le premier bloc Haiku défaut ajoute aussi
un ID 88 inexistant, avec un décalage local des traductions. Il ne faut donc pas
attribuer tous les échecs à la seule présence des balises. Aucune tentative de
réparation ou de reprise sur des blocs plus petits dans cette campagne ; un
échec observé ici ne prouve pas qu'aucune autre configuration ne peut fonctionner.

## Références et suites

Les deux premiers blocs de dix minutes testés avec Luna (corpus et Sirat)
comportent huit appels Quran invalides exécutés chacun : combinaison de recherche
arabe et référence exacte, ou fin de plage inférieure au début. L'autre bloc
contient des appels valides. Haiku emploie mieux les arguments sur certains blocs,
mais propose aussi des versets ne correspondant pas au fragment réellement cité.
Une référence affichée ne remplace pas le contrôle du texte retourné et du fragment.

Points consignés pour une amélioration distincte, sans altérer le comparatif :
[arguments, artefacts et alignement](future/TRANSLATION_QUALITY_AND_REFERENCES.md).
Ces défauts ne justifient pas de changer automatiquement de modèle.

## Preuves et reproduction

- [Résultats chiffrés et empreintes](../web/review/haiku-production-luna/results.json).
- [Exemples commentés](../web/review/haiku-production-luna/observations.json).
- [Runner, bornes et commande Make](../web/review/haiku-production-luna/README.md).
- Originaux immuables : `data/model_outputs/haiku-production-luna-20261008/`,
  requêtes/réponses et entrées conservées sans clé API.

Build natif réussi ; tests benchmark/research/references et tests ciblés
`TranslationResearchAndProvenance`, `ProviderStructuredWireValidation`,
`ProviderStatusesAndSecretPlacement` réussis ; vet et diff vérifiés.
Le test du transport vérifie que le raisonnement évalué, le corps journalisé et
le corps réellement envoyé sont identiques, sans journaliser les credentials.
Aucun déploiement ni push.
