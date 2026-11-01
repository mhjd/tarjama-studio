# Essais de rendu avec des prises Qwen existantes — 1er novembre 2026

Trois extraits de 10 s de la copie en lecture seule de Sirat (vers 5, 15 et
30 min) ont été traités avec les trois fichiers WAV produits lors de l'essai
Qwen du 18 octobre : 11,44 s, 13,36 s et 13,28 s. Leurs empreintes sont,
respectivement, `bca4f208658fd5f68b5b6f5744311cae67cdaed5f3f6731d4c41198e6da6a4b0`,
`05ea69f10cd1fc7783b770e2420555192383c7ca346556d85a1c789551914307`,
`ef64725068e92e5ca50a0cfc88e79f4092387e1b57b93cd3708e5c95aba0ee78`.
Les sources et prises originales n'ont pas été modifiées ni copiées dans le dépôt.

**La correspondance entre les phrases des WAV et les extraits arabes n'est pas
connue.** Il s'agit d'un contrôle de traitement audio/vidéo, pas d'une traduction
ni d'un exemple à publier. Les trois prises ne démontrent pas trois voix
candidates différentes. Le texte incrusté indique explicitement l'essai technique
et l'absence de synchronisation ; ce carton ne teste ni l'alignement ni S1.
Les vidéos temporaires ont été supprimées avec
le conteneur, aucun fichier de résultat contenant la conférence n'a été conservé.

Le conteneur était isolé du réseau, racine en lecture seule, 2 CPU, 1 Gio de RAM,
128 processus et 768 Mio de /tmp. Les médias étaient montés en lecture seule et
le travail transitoire supprimé à la sortie. L'image média utilisée était
`sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`.
Les sélections source ont été réduites à 640 pixels de largeur pour cet essai.

| Extrait | Voix existante | Recalage et assemblage | Mixage et encodage | Total avec extraction et décodage | Temporaire observé |
| --- | ---: | ---: | ---: | ---: | ---: |
| 5 min | 11,44 s | 1,77 s | 2,42 s | 6,73 s | 6,61 Mo |
| 15 min | 13,36 s | 2,37 s | 3,18 s | 7,80 s | 8,86 Mo |
| 30 min | 13,28 s | 1,97 s | 2,62 s | 7,20 s | 7,73 Mo |

Les bornes incluent les médias **extraits**, pas la vidéo source de 301 Mio,
les modèles ou le stockage d'une heure complète. Pic mémoire cgroup observé :
229 Mo. Les durées comprennent la vérification du décodage mais pas la synthèse,
l'alignement Whisper ou une attente de file. Les vitesses d'image recalée étaient
entre 0,50× et 0,71× après l'introduction pour ces associations arbitraires ;
ce n'est pas une prévision pour des phrases correctement appariées.

Le code exécuté est `web/dubbing/qualify_existing_audio.py`. Il mesure les
zones d'énergie avec FFmpeg : elles servent uniquement à exercer le mixage et
**ne qualifient pas** la détection WebRTC de parole et de silences. L'audio
français garde sa durée naturelle à moins de 0,02 s d'arrondi près. Les trois
sorties MP4 ont été entièrement décodées. `results.json` contient les mesures.

Une seconde série ajoute un extrait dont les deux premières secondes ont été
rendues silencieuses. La première zone sonore détectée commence à 3,393 s ;
l'introduction atteint 1,5 s de signal à 5,736 s et la piste française est
silencieuse jusque-là. C'est un test sur l'énergie, pas une validation VAD.
Le pic d'échantillon décodé des quatre mix est compris entre −4,6 et −3,0 dBFS ;
ce n'est ni une mesure de crête inter-échantillon ni une preuve d'intelligibilité.
Les mesures sont dans `results-silence-and-peaks.json`. La vitesse de la portion
recalée atteint 0,355× dans ce cas artificiel : ce résultat appelle une écoute,
mais les voix et les passages sources ne correspondent pas, donc ce chiffre ne
préjuge pas de la vitesse d'un véritable doublage apparié.

Les six services Tarjama actifs étaient prêts pendant l'essai et après celui-ci,
mais aucune mesure de latence utilisateur n'a été effectuée : on ne peut donc
pas conclure à l'absence d'impact en production. Aucun appel IA, téléchargement de
modèle, génération utilisateur ou déploiement n'a été exécuté.

## Ce qui bloque encore le parcours complet

Les poids Qwen/Whisper et le binaire de l'essai VPS ne sont pas accessibles au
compte applicatif ; le disque annexe refuse la lecture. Le réseau direct vers le
registre de modèles n'est pas disponible depuis ce shell. Aucune permission ou
politique réseau n'a été modifiée. Le rendu testé ne qualifie pas la synthèse,
l'alignement des mots ni l'intelligibilité : impossible de comparer les trois
voix ou d'activer le doublage sur la foi de ce test. La demande groupée pour un
profil administré et les actifs est dans `docs/DUBBING_ADMIN_REQUEST_20261101.md`.


## Correction de l'adaptation Whisper

L'examen du code officiel PyTorch Whisper a révélé une différence avec MLX : le
spectrogramme est indexé `(bandes mel, trames temporelles)`. L'adaptation
préparée rognait le mauvais axe. Elle est corrigée et vérifie maintenant la
taille attendue avant l'alignement. Un test de contrat reproduit cette géométrie
avec des objets simulés ; il ne remplace pas l'exécution avec le vrai modèle.
Source : https://github.com/openai/whisper/blob/main/whisper/audio.py.
