# Qualification privée en deux volets

Ne lancer aucun calcul long avant le résultat du test administrateur de la vraie commande worker, la vérification des réservations et un créneau coordonné. Aucun déploiement ni activation publics. Cette procédure remplace la dépendance à une conférence de deux heures déjà traduite : les deux volets répondent à des questions différentes.

## 1. Sirat réel : parcours complet et qualité

Reprendre une copie privée du pilote Sirat existant : source de 3 612,829 s, 315 186 658 octets, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`, 966 segments réels. Les 69 checkpoints du banc `tts-recovery-7396a96f` sont déjà qualifiés par l'administrateur sur une copie ; la commande worker réelle est en cours de test séparé. Ne pas écraser ce banc, la source, les anciens pins, les reçus ou les journaux. Le retour de ce test conditionne la suite ; vérifier nombre de checkpoints, prochain ordinal et phase, pin, bail et opérations distantes avant toute reprise. Ne pas régénérer les 35 prises déjà validées.

Construire les images privées depuis le commit applicatif courant, avec les modifications de délai et d'interface ; figer binaire SHA, digest OCI et config CRI. Le pilote `web/deploy/qualification/long-sirat/README.md` reste spécifique aux IDs Sirat. Préparer copie DB/journal/fixture, mTLS, source pin et volumes privés avec l'administrateur ; les anciens montages loop `tts-final-qualification` et `tts-audio-qualification` ne doivent pas être supposés actifs. Définir un délai explicite et surveiller les réserves ; une échéance déjà inscrite n'est pas prolongée par simple redémarrage. Ne pas relancer un job annulé sans procédure de récupération autorisée et reçus vérifiés.

Vérifier le premier MP4 avant, pendant et après la suite du doublage, puis son SHA, sa taille, ses pistes et son décodage. Vérifier le second de même après publication durable et ACK, puis inspecter/écouter plusieurs repères début, milieu, fin et transitions de lots : voix, introduction de l'original, silences, synchronisation et lisibilité des sous-titres. Un décodage réussi ne démontre pas la qualité linguistique. Comparer SHA et taille aux reçus, relever CPU, RAM, disque et temps par phase, ainsi que pin/handoff nettoyés après réconciliation. La source d'une heure ne valide pas la limite de deux heures.

## 2. Deux heures synthétiques : limites, quotas et reprise

Générer sur stockage privé administré une source synthétique de **7 200 s**, 1920×1080, 24 images/s et audio avec alternance parole simulée/silence, inférieure à 1 Gio. Cela teste durée, résolution et transport ; une image noire ne représente pas le coût ou le débit d'une vraie conférence. Le producteur et ses quotas sont à définir avec l'administrateur, sans écrire dans les montages loop retirés. Exemple de filtres à utiliser avec une image ffmpeg privée épinglée :

```text
-f lavfi -i color=c=black:s=1920x1080:r=24:d=7200
-f lavfi -i sine=frequency=440:sample_rate=48000:duration=7200
-af 'volume=if(lt(mod(t\,30)\,20)\,1\,0):eval=frame'
-c:v libx264 -preset ultrafast -c:a aac -movflags +faststart
```

La syntaxe de ces filtres a été vérifiée sur deux secondes avec l'image privée `tarjama-dubbing-tests:derived-api-worker-dc597d2` et une sortie nulle ; la génération sur deux heures n'a pas été exécutée. Enregistrer le fichier sous un nom synthétique fixe via l'administrateur, puis vérifier avec ffprobe durée, cadence, audio, taille ≤ 1 Gio et SHA256. Si le fichier dépasse la borne, refuser et redimensionner une fixture de test ; ne pas changer les limites de production.

Générer séparément `segments.json` avec `python3 web/dubbing/long-qualification/prepare_stress_segments.py --output <nouveau-chemin-prive>`. Le fichier contient 240 segments synthétiques, chacun de 20 s suivi de 10 s de silence, sans données utilisateur ; la dernière pause finit à 7 200 s. Les mêmes trois textes alternent et représentent une charge vocale limitée : cette fixture ne prouve ni coût d'une conférence dense, ni qualité réelle, ni diversité linguistique. Elle permet d'exercer les fenêtres, la fin de piste, le stockage, les interruptions et l'assemblage sur une durée de source de deux heures. Les mots ne sont pas censés correspondre à la tonalité. Une source vidéo noire sous-estime potentiellement le temps et la taille d'un rendu réel.

Après génération, suivre `validate_source.py` avec SHA et `--duration-ms 7200000`, puis `prepare_fixture.py` avec un schéma privé neuf, nom de média synthétique et répertoire nouveau. Fixer source, segments et reçu de pin identiques entre API et courtier. Adapter et tester le manifeste et le pilote à ces nouvelles identités : ceux de Sirat sont volontairement codés pour Sirat et ne doivent pas être substitués sans revue. Définir un seul job, le profil CPU et le plafond mural selon budget mesuré, sans sous-entendre que 48 h sont réservées ; arrêter proprement si mémoire/disque atteignent les seuils administrés. Le plafond de 10 Gio libres et les limites CPU/RAM restent inchangés.

Tester l'interruption et la reprise sur une copie jetable : après plusieurs checkpoints et autour de l'assemblage/publication, tuer le worker, observer bail et état distant, puis reprendre les mêmes IDs ; vérifier l'absence de synthèses répétées, les ACK, la protection contre version changée et l'absence de publication partielle. Tester séparément l'annulation et la réconciliation de pin/handoff. Examiner les fenêtres 0–2 s, 7 196–7 198 s et la dernière 7 198–7 200 s contre le PCM continu si le profil le permet, puis les deux MP4 en flux et les compteurs de ressources. Les vérifications peuvent lire les MP4 plusieurs fois mais ne doivent pas les recopier intégralement.

## Limites visibles et refus

L'import annonce désormais 1 Gio et refuse un fichier trop gros avant la création du projet dans le navigateur ; le serveur rejette immédiatement une requête dont `Content-Length` dépasse cette borne avec HTTP 413. Pour un flux dont la taille n'est pas connue à l'avance, la limite serveur pendant lecture reste nécessaire ; la requête peut déjà avoir réservé le projet avant son rejet. L'interface du doublage annonce 2 heures et 1 Gio maximum, et l'API refuse explicitement une durée dépassant deux heures. Ces changements ne sont pas déployés. Les exports vidéo produits et les formats YouTube ont aussi des quotas propres : une source respectant 1 Gio ne garantit pas que tous les fichiers intermédiaires ou finaux soient admissibles.

## Besoins administrateur groupés

Après le test worker en cours : source Sirat privée et copie du banc récupéré, courtier privé/mTLS et images finales épinglées, volume livraison RO et journal durable, PostgreSQL synthétique, source synthétique 2 h/1080p et profils adéquats, digest image ffmpeg, plan de réservation par phase (y compris sortie et éventuels doublons), cgroups consultables, seuils mémoire/10 Gio et fenêtre d'exécution. Mesurer l'espace libre et les jobs concurrents avant admission ; les 34 Gio de plafonds cumulés pathologiques ne sont pas une réservation exigée. Les 1 Gio de limite source ne sont pas une garantie de sortie. L'échantillon réel Qwen, les 2 h synthétiques et la panne de nœud ne sont pas encore qualifiés.
