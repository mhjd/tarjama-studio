# Découpage adaptatif Qwen : candidat hors intégration

Le runner communiqué utilise actuellement `-c 1536`, `-n 768` et des lots de 32. Le contexte est partagé entre le conditionnement vocal, le texte et la génération ; le nombre exact de tokens et le coût du conditionnement ne sont pas encore exposés. La cadence empirique de 12 unités audio par seconde ne constitue pas une borne de preuve. L'ancien parseur applicatif attend un objet JSON unique et ne reconnaît pas encore `context_exhausted` ; le JSON suivi de stderr générique n'est pas un signal exploitable. Ne pas raccorder une détection par recherche de texte dans stderr ni supposer un comptage proportionnel aux caractères.

`dubbing_context_plan.go` prépare deux primitives **non raccordées au worker** :

- planifier les fragments avec un oracle externe qui fournit les vrais comptes du modèle et une réservation maximale audio, en additionnant prompt, texte, audio et marge sans débordement ;
- après un futur signal structuré et authentifié de contexte épuisé, subdiviser de façon déterministe aux frontières de mots, de préférence aux ponctuations proches du milieu, avec profondeur maximale 6.

Les fragments conservent exactement tous les octets dans leur ordre ; un mot indivisible ou un dépassement du nombre de fragments conduit à un refus complet. Chaque fragment garde les bornes temporelles du paragraphe parent : aucun temps de mot n'est inventé. L'alignement devra être effectué sur l'audio complet assemblé et le texte parent, puis le rendu S1 utilisera ces temps. Le planificateur ne produit aucun audio et ne modifie aucun checkpoint actuel.

## Raccordement encore nécessaire

1. Le runner doit exposer et qualifier son propre tokenizer et les coûts exacts de préremplissage/conditionnement, la limite effective et une borne de génération audio tenant dans le contexte. Il doit aussi indiquer une fin complète explicite ; une sortie partielle ne doit jamais être prise pour une phrase achevée. La réservation d'audio est une borne, pas une durée prédite.
2. Le courtier doit exposer un reçu structuré authentifié et non ambigu `context_exhausted`, lié à l'identifiant d'opération, à l'image et au profil, sans texte utilisateur ; sa gestion doit conserver le diagnostic privé. Les autres erreurs, y compris inconnues ou mémoire système, ne doivent pas déclencher ce découpage.
3. Persister transactionnellement un arbre borné de fragments sous l'identité immuable du paragraphe existant : version/génération, empreinte du texte complet, intervalles d'octets, ordre, parent/enfants et statut. Chaque sous-prise a une clé et un checkpoint propres. Reprise après interruption : vérifier les empreintes et réutiliser les sous-prises validées, sans remplacer les 142 checkpoints déjà acquis ni relancer un fragment terminé. Une annulation ou une modification du projet interdit toute publication tardive.
4. Assembler les sous-prises dans l'ordre sans en supprimer ; auditer l'intégralité du texte et de l'audio, puis effectuer l'alignement du paragraphe complet. Ne marquer le checkpoint parent achevé qu'après validation de tous les enfants. Un dépassement répété entraîne une nouvelle subdivision jusqu'à la borne, puis un échec explicite préservant les preuves et les parties déjà validées.
5. Tester sur PostgreSQL isolé et courtier simulé : crash avant/après chaque commit et ACK, reprise de sous-prise, réponse perdue, annulation, changement de version, limites, mot indivisible, unicode, absence de troncature ; qualifier ensuite le vrai runner/courtier, les raccords audibles et les horodatages sur extrait privé.

Les tests actuels ne prouvent ni le comptage Qwen, ni la génération, ni la persistance ou la reprise des sous-prises. La seconde reprise manuelle de l'ordinal 71 est indépendante et ne résout pas cette limite de contexte.
