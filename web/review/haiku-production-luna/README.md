# Haiku 4.5 face à Luna en production

> Après la campagne du 8 octobre, le propriétaire a retiré les outils Internet
> du runner partagé. Les résultats conservés ci-dessous sont historiques et
> incluent encore Parallel. Réexécuter la commande utilise maintenant seulement
> les outils locaux, sans reproduire cette ancienne condition web.
> Voir `docs/AGENT_WEB_DISABLED_20261008.md`.


Comparaison opt-in, sans base applicative, sans worker, sans media et sans
modification des projets. Appels OpenRouter payants, clé gérée lue depuis un
fichier, jamais journalisée.

Le binaire utilise les vraies fonctions de découpage, contexte, prompt,
recherche et validation. Luna conserve `medium`; Haiku est testé avec son défaut
et avec `medium`. Le seul override de raisonnement est dans le transport du
binaire de benchmark et son corps exact est enregistré. L'application reste
inchangée. Maximum 10 minutes, 300 segments ou 32 000 octets arabes par bloc,
deux voisins de chaque côté lorsque disponibles. Prompt
`translation-parallel-v5-quran-only`, outils `quran_fr` et Parallel.

Trois blocs par configuration : deux du corpus historique de 384 segments,
puis le premier bloc de Sirat (145 segments). Ce sont des données déjà connues,
pas un jeu indépendant tenu à l'écart. Aucune optimisation du prompt à partir
des résultats. Les sorties rejetées restent rejetées ; leur texte est consulté
uniquement pour diagnostiquer les erreurs, sans créer de traduction réparée.

Pour répéter (neuf générations maximum, sans retry) :

```sh
make web-haiku-compare COMPARISON_OUTPUT=data/model_outputs/haiku-luna-NOUVEL-ID
```

`HAIKU_GO_BIN` permet de choisir un autre Go local. Modules/caches hors réseau.
Le runner s'arrête entre les essais si le coût observé atteint 0,75 $, ou après
un timeout/incident de transport. Ce seuil n'est pas une limite de dépense côté
fournisseur : un appel en cours peut le dépasser. Chaque génération conserve
les bornes actuelles de l'application, six requêtes maximum et cinq minutes.
La poursuite après une réponse invalide concerne le bloc indépendant suivant,
jamais un retry du même bloc.

L'exécution du 8 octobre a d'abord testé les six générations par défaut, puis les
trois Haiku medium, sans relancer les blocs déjà traités. `run.py` reproduit ces
neuf conditions, dans un ordre intercalé. Les caches et les fournisseurs peuvent
varier : coût et vitesse ne sont pas des garanties.

Agrégation sans appel réseau :

```sh
python3 web/review/haiku-production-luna/metrics.py data/model_outputs/haiku-production-luna-20261008
```

Latence : horodatage du premier corps de requête au dernier corps de réponse,
excluant la vérification réseau préalable. Les coûts viennent de `usage.cost`,
y compris les sorties invalides. Si une réponse manque, le coût disponible est
incomplet, jamais présenté comme le prix d'une traduction complète. Les balises
Markdown peuvent être ignorées pour une lecture diagnostique ; la présence des
IDs est analysée séparément et ne certifie pas l'alignement du sens.
