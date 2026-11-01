# Qualification locale du doublage — 1 novembre 2026

## Résultat et limites

Cinq rendus complets, correspondant réellement aux textes prononcés, ont été produits hors production à partir de trois passages distincts de Sirat : les trois voix sur un passage de 23,06 s, puis la voix 4482 sur des salutations (12,72 s) et des noms propres (17,38 s). Chaque rendu combine Qwen Base 1.7B Q4, alignement Whisper Base, VAD WebRTC, adaptation de la vidéo et de son audio, voix naturelle, mixage et sous-titres S1 du web. Les MP4 ont été décodés entièrement ; les trois premiers ont été remis au propriétaire. Il choisit 4482, classique, par défaut.

Ces essais courts ne prouvent pas la qualité sur toutes les voix ou une conférence entière. Les scores d'alignement sur un texte déjà connu ne constituent pas une évaluation indépendante de l'intelligibilité, ni de la fidélité ou de la synchronisation perceptible. Aucune évaluation auditive indépendante exhaustive n'est revendiquée. Le courtier utilise uniquement l'audio de référence ; ce conditionnement diffère de l'essai MLX audio et texte. Les transcriptions livrées avec les références n'ont pas toutes été vérifiées à l'écoute et ne sont pas utilisées par ce courtier.

## Mesures de comparaison

Même texte, même source, graine 42, température 0,3 ; un travail à la fois, plafonné à 2 CPU. Temps du courtier entre création et fin, comprenant attente et chargement, pas temps CPU pur :

| Référence | Voix générée | Synthèse | Alignement | Durée finale | Vitesse après introduction |
| --- | ---: | ---: | ---: | ---: | ---: |
| 4482 | 17,52 s | 116 s | 33 s | 20,875 s | 1,121× |
| 1770 | 16,72 s | 103 s | 23 s | 20,083 s | 1,172× |
| 6318 | 16,88 s | 116 s | 30 s | 20,250 s | 1,161× |

Le rendu S1, recalage et assemblage a pris respectivement 6,59, 6,29 et 6,25 s, hors extraction et décodage de vérification. La durée de la voix produite et celle de la vidéo diffèrent : il ne faut pas extrapoler sans précaution en temps par heure de vidéo. Le contrôleur du troisième essai a été suspendu temporairement lorsque la charge de la machine montait ; les temps ci-dessus viennent du courtier et non du temps écoulé côté contrôleur.

Salutations : 15,76 s de voix, synthèse 111,48 s, alignement 24,16 s ; vidéo finale 18,25 s. Noms : 14,72 s de voix, synthèse 99,5 s, alignement 18,14 s ; vidéo finale 18,458 s. Ces deux derniers temps sont ceux du contrôleur, incluant le protocole et l'attente. L'extrait noms a nécessité environ 11,7 Mio de fichiers temporaires observés, hors source originale et modèles ; ce chiffre n'est pas un plafond pour une conférence. Le pic du conteneur média pour les trois premiers rendus était de 553,6 Mio, sans les modèles. Le minimum de mémoire disponible observé pendant une partie des essais était environ 3,81 Gio et la charge moyenne sur une minute a atteint 5,8 sur 6 CPU logiques ; ce sont des mesures globales, pas une preuve d'impact nul sur les autres services.

Les mots reconnus pour l'alignement ont été vérifiés contre le texte fourni, sans perte de jeton normalisé dans les trois comparaisons principales ; les frontières ont été ensuite fournies au moteur S1 existant. La voix reste à vitesse naturelle. L'original est audible au début en tenant compte de la parole détectée, puis atténué dans le mix. Aucun fichier de projet vivant n'a été modifié.

## Références et droits

Les trois références reçues du propriétaire correspondent octet pour octet aux fichiers épinglés : 4482 `93fc6d6cfaf93382c9a841fd16f30130ac8051e1e273251aa3e89ec184494792`, 1770 `24d23f816680e118b9c11595bcf190b673e1bb1874f5a09720cf4b15247a437b`, 6318 `99998d7cb5591b7e3d54166e1e8ecaf341b3ced2ad833ae2c3df3548d66dd924`. Le dépôt Kyutai indique CC BY 4.0 pour ces voix CML-TTS : conserver l'attribution CML-TTS, Kyutai et ai-coustics, ainsi que les liens et les mentions de modification. Les aperçus contiennent une attribution en métadonnées ; l'interface et les fichiers de production doivent rendre les crédits accessibles. Qwen Base annonce Apache 2.0. Consulter les licences et conditions à la distribution effective :

- https://huggingface.co/kyutai/tts-voices/blob/323332d33f997de8394f24a193e1a76df720e01a/README.md
- https://www.openslr.org/146/
- https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-Base

## Reproductibilité et suite

`web/dubbing/qualify_broker.py` pilote le courtier de qualification local, vérifie les empreintes avant ACK et conserve des checkpoints ; `qualify_complete_render.py` utilise le S1 web par `cmd/dubbing-s1`. Ces scripts sont des outils d'essai, pas un pilote de production. Les médias, références et transcriptions restent hors Git dans le cache privé. Les sorties sont vérifiées avant reprise et des unités déjà acquittées ne sont pas relancées.

Le courtier est réservé aux essais locaux, et son accès depuis les pods n'est pas qualifié. La connexion du worker applicatif, la file durable complète, la reprise et l'annulation réelles de bout en bout, la protection contre publication périmée, l'isolation du rendu et une estimation fondée sur des historiques restent à intégrer et qualifier. Aucun déploiement ni dépense API n'a été effectué. Voir `docs/DUBBING_ADMIN_REQUEST_20261101.md` pour les besoins d'infrastructure.

Vérifications complémentaires : suite backend et worker sur PostgreSQL isolé, compilation et `go vet` réussis ; test du pont S1 sans mutation des segments réussi. Une reprise de campagne terminée a vérifié les empreintes sans relancer de rendu ; une reprise partielle a conservé les deux premiers rendus vérifiés et n’a recalculé que le troisième. Ces vérifications portent sur les scripts de qualification et ne remplacent pas la qualification du futur worker applicatif. Après essais, les six services de l'atelier déclarés actifs sont prêts.
