# Contrôleur privé depuis144 — livraison figée du 13 novembre

Code : `web/deploy/qualification/context144/{controller.py,full_guard.py,state.py}`; tests `test_context144.py`. Aucun changement Go, ConfigMap ou manifeste du pilote142. Le fichier préexistant `prepare_exit1_admin.py` reste hors commit. **14 tests hors réseau PASS**, puis revue indépendante et 14 tests PASS rapportés par l'administrateur (0,563 s). Aucun contrôleur réel, modèle ou compilation lancé par cet agent.

Le job unique est `955d0ec1fa2ba59703cd6d166046e6af`, namespace `tts-long-13806e73`, 91 paragraphes : 144 unités acquises, 19 paires restantes, puis export. Le contrôleur appelle exclusivement le vrai binaire `dubbing-worker --qualification-one-unit`, au plus64 invocations globales et4 tentatives conservées par position. Il vérifie la source, le pin mTLS, l'ancien échec inconnu toujours sans ACK, les empreintes des144 premiers checkpoints/fichiers et de la ligne du premier export. Les MD5 SQL de comparaison font32 caractères; les SHA256 des artefacts et de la baseline font64 caractères. Ils ne sont pas confondus.

`prepare` installe deux petits scripts dans `/journal/context144-control/code` et scelle la baseline à144, sans worker. Les scripts sont rehashés avant chaque exécution. Le contrôleur partage le flock du pilote142 et refuse une préparation pendant son unité active. Il accepte un nouveau Pod UID de même nom avec mêmes volumes/identités; il revérifie conteneurs/images et délai réel du nouveau pod, sans figer son ancien UID. Après perte de réponse, il lit la progression DB plutôt que resynthétiser un checkpoint acquis. Un job failed/cancelled/stale entraîne un arrêt, jamais une reprise inconnue ou un effacement SQL du bail. Une lease active est attendue; une lease expirée peut être reprise par le worker existant avec ses clés idempotentes.

Fenêtre demandée **18000 s (5 h)**, pod **21600 s (6 h)** recréé selon reçu administrateur UID `8e14b35a-b4ca-4fd1-b7e0-9f752af0d19b`, début vers11:45 UTC. Un plafond global durable ne peut pas être prolongé par redémarrage ni changement de window-id (maximum paramétrable8 h). Une unité n'est pas commencée si son budget ne tient plus : synthèse1200 s, alignement600 s, rendu3600 s, avec60 s de marge. Le fichier STOP et SIGTERM/SIGINT demandent un arrêt **entre unités**, sans CancelDubbing ni annulation utilisateur. SIGHUP est ignoré; utiliser le service autonome ci-dessous pour ne pas dépendre de SSH.

Garde : racine10 Gio, mémoire3,5 Gio, annexe12 Gio pour Qwen/reprise mémoire et10,75 Gio pour média/alignement/réconciliation finale. Admission mémoire7,5 Gio, marge racine128 Mio, admission disque couvrant le pic de phase plus128 Mio. Les petites unités réservent une marge supplémentaire128 Mio; le pic du rendu est attesté séparément. Watchdog hôte toutes5 s : ressources + DiskPressure explicitementFalse, heartbeat privé; watchdog pod toutes2 s, heartbeat périmé après30 s. Une anomalie déclenche SIGTERM du seul binaire (puis SIGKILL après30 s si nécessaire), conserve journaux/checkpoints et arrête le contrôleur pour inspection. Ce mécanisme d'urgence n'est pas une annulation utilisateur; il ne fabrique aucun diagnostic mémoire et n'acquitte aucun échec inconnu.

À182, le contrôleur écrit `COPY_ROOT/context144-controller/render-request.json` et **attend** la réservation, sans appeler le worker d'assemblage. L'administrateur doit créer atomiquement `COPY_ROOT/context144-render-approval.json`, root:root0600, avec :

```json
{"version":1,"request":"OBJET_EXACT_DE_render-request.json","expires_unix":"ENTIER_ECHEANCE","profiles_reserved":true,"output_reservation_bytes":1073741824,"peak_additional_bytes":"ENTIER_PIC_ADDITIONNEL_VALIDE"}
```

Remplacer les placeholders : `request` est l'objet JSON complet, les deux nombres marqués sont des entiers, pas des chaînes. Le reçu lie source, job, image, baseline144, les182 checkpoints et les profils. Le pic additionnel doit couvrir les **chevauchements de toute l'unité assemble** (source/VAD, TAR/FLAC retenu, voix uploadée, MP4), pas seulement le MP4. Admission avant cette unité : `10,75 Gio + peak_additional_bytes +128 Mio`; les gardes restent actives pendant son exécution. Aucun nouvel encodage vidéo intermédiaire : le worker réutilise ses algorithmes TAR/VAD/S1 puis rendu direct unique.

Reçu infrastructure administrateur : quota privé MP4 réduit de8 à1 Gio, check/redémarrage PASS, réservation physique entrées+sortie **1 885 339 648 octets**, sortie1 Gio allouée, libre pendant essai **12 619 534 336 octets**. Job synthétique `27a1b221e3eab503b8befee44c5b18ab` jamais démarré, annulation/ACK propres, pin inchangé. Cette mesure de réservation directe ne prétend pas mesurer à elle seule tout le pic de l'unité assemble. L'approbation finale est produite après les182 checkpoints, selon les mesures administrateur.

Fin : publication DB fenced + ACK, vérification en flux du SHA/taille du second MP4 dans `/delivery`, sans copie complète. La ligne du premier export doit rester identique. Ce pod n'expose pas d'API et ne vérifie pas son téléchargement HTTP ni l'écoute du résultat. En cas d'ACK perdu après publication, une invocation supplémentaire du worker réconcilie seulement les opérations déjà commises; aucun autre job n'est présent. Les sorties et traces restent privées; aucun nettoyage automatique des preuves ni déploiement public.

## Commandes administrateur

Préparer une copie root-owned de `context144/`, `context142/` et `long-sirat/resume_checkpoint_check.py`, dans une même racine `QUALIFICATION_ROOT`. Préserver les octets du helper142 correspondant au ConfigMap courant. Le contrôleur utilise `k3s kubectl`, l'identité mTLS montée existante et les Secrets; aucune valeur de secret n'est fournie en argument. `PRIVATE_CONTEXT` et `QUALIFICATION_ROOT` sont des valeurs non secrètes.

```sh
python3 -B "$QUALIFICATION_ROOT/context144/controller.py" \
  --context "$PRIVATE_CONTEXT" --namespace tts-long-13806e73 --action prepare

systemd-run --unit=vps-context144-full-20261113 --collect \
  --property=Type=exec --property=KillMode=process \
  --property=TimeoutStopSec=3720 --property=RuntimeMaxSec=19800 \
  /usr/bin/python3 -B "$QUALIFICATION_ROOT/context144/controller.py" \
  --context "$PRIVATE_CONTEXT" --namespace tts-long-13806e73 \
  --action run --window-id sirat-20261113 --wall-seconds 18000
```

Le délai du pod est lu dans sa spec/startTime; le contrôleur prend le minimum entre cette échéance et son intention durable. S'il n'est pas exposé dans la spec, fournir `--pod-deadline-unix` avec l'échéance administrative réelle. Les logs applicatifs sont dans `journal/context144-control`, les décisions/ressources/receipts et `finished.json` dans `COPY_ROOT/context144-controller`. Un fichier `STOP` dans ce dernier dossier suspend entre unités; supprimer uniquement ce marqueur avant reprise, jamais les intentions/délais/baselines. Rejouer la même commande réutilise les intentions; une échéance dépassée exige revue, pas une remise à zéro automatique.

Tests exécutés : parsing AST de tous les scripts (dont garde corrigé avant livraison), conservation baseline144 malgré nouveau Pod UID, refus d'identité/annulation/altération, attente ressources sans worker, interruption à une frontière, délai global non réinitialisable, plafond8 h, approbation liée aux182 et sortie1 Gio, réconciliation ACK finale, simulation de39 appels unitaires jusqu'à publication. Les modèles, DB, transports et ressources de cette simulation sont simulés. Le vrai parcours autonome, son watchdog en pod et le rendu final restent à qualifier par l'administrateur; ils n'ont pas été exécutés ici.
