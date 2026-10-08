# Observations du comparatif Haiku/Luna — 8 octobre 2026

Le modèle de production reste GPT-6 Luna medium. Aucun déploiement ou traitement
sur un projet utilisateur dans ce comparatif.

## Arguments de quran_fr

Sur le premier bloc du corpus de 15 min 40,7 s et sur le premier bloc de Sirat,
Luna propose huit appels locaux exécutés par bloc, tous rejetés comme
`invalid_query`. Il envoie notamment simultanément la référence et
`arabic_query`, ou `end_verse=1` alors que le verset de début est supérieur à 1.
Le résultat d'outil explique la contrainte, mais le modèle ne se corrige pas
suffisamment avant l'épuisement du budget local. Les citations sortent alors
sans vérification locale. Ce comportement n'est pas systématique : le deuxième
bloc du premier corpus contient des recherches locales réussies.

Ne pas inventer de références pour compenser. Avant un correctif : comparer une
conception de schéma excluant les paramètres incompatibles et la description
actuelle, sur plusieurs corpus distincts, avec les véritables appels et
validation locale. Conserver le rejet des plages invalides et le budget borné.

## Artefacts dans les champs traduits

Dans la réponse Luna du deuxième bloc, ID 335, le français contient littéralement
`»},{` à sa fin. L'enveloppe JSON et les IDs sont pourtant conformes. La validation
actuelle ne prouve donc pas l'absence d'artefacts internes. Prévoir un contrôle
explicite des signatures techniques manifestes, sans rejeter de la ponctuation
ou des citations ordinaires ; ne pas corriger silencieusement le sens.

## Répartition sémantique

Haiku medium rend les IDs attendus mais décale une longue portion du premier
bloc à partir des IDs 193–195. Luna déplace aussi quelques fragments voisins,
par exemple la fin de la phrase aux positions 17–19 de Sirat. Un contrôle des IDs
seuls ne prouve pas l'alignement de la parole et de la traduction. Ne pas accepter
une simple réparation des balises Markdown comme qualification linguistique.

Preuves immuables : `data/model_outputs/haiku-production-luna-20261008/`.
Voir le rapport principal pour le protocole et les limites.
