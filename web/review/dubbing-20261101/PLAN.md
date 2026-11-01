# Relecture unique et doublage — protocole de préparation

Base web : 60749a3 ; prototypes récupérés depuis origin/tts-local-experiments,
commit demandé 3a57a42. Aucune fusion globale, aucun déploiement.

Ordre : préserver la sauvegarde/identité et S1, page unique, consigne de
traduction, planification durable du doublage, exécuteur isolé à qualifier.

Mesures réelles prévues avant activation : trois références clonées sur un même
texte court varié (ponctuation, termes islamiques, noms, chiffres), puis plusieurs
extraits disjoints avec silence/bruit et pauses. Conserver paramètres, graines,
empreintes, durées source/voix/calcul et pic RSS/disque ; mesurer synthèse,
alignement, recalage, mixage et encodage séparément. Écoute humaine requise.

Premier niveau : réutiliser les preuves du 18 octobre sans les rejouer. Pas de
téléchargement de modèles ni de génération utilisateur. Modèle/rapport non
accessibles au début de l'inspection : recherche du chemin demandée au propriétaire.
L'essai CPU 2 vCPU/4 Gio communiqué n'est pas une qualification des voix ni du
parcours complet. Le disque principal est à 90 % ; ne pas y charger plusieurs
Go de modèles ou une vidéo utilisateur.

Bornes envisagées, à qualifier et faire administrer : une opération lourde,
paragraphes indépendants, 2 vCPU/4 Gio comme référence, aucun passage automatique
à 6 vCPU. Comparaison 2/3/4 vCPU uniquement après profil autorisé et sur corpus
figé, avec budget total de temps et critères d'arrêt mémoire/disque/latence web.
Aucune modification de quota/pare-feu/profil par l'agent applicatif.

Un profil qualifié et des références/licences épinglées sont requis avant
activation de la case de doublage. L'export original doit rester indépendant et
utilisable si le doublage attend, échoue ou est annulé.
