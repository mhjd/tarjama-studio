# Demande administrateur : qualification du doublage, sans activation publique

Le propriétaire a demandé la préparation de l'intégration, sans déploiement ni
nouvelle dépense. La branche locale reste `web-vps`. Lire
`web/dubbing/README.md` et `web/review/dubbing-20261101/PLAN.md` avant les essais.

Merci de fournir dans un emplacement lisible du compte codex :

1. Le commit du moteur, les options, les SHA256 des poids Q4 et de leur
   projection ainsi que les conditions d'isolation, s'ils sont disponibles. Il
   n'est pas nécessaire de retrouver l'ancien rapport pour poursuivre : trois
   WAV de l'essai sont déjà accessibles sous `/home/codex/share/qwen3-tts-20261018/`.
2. Un accès **en lecture seule via un profil isolé dédié**, aux modèles Qwen Base
   1.7B quantifiés et Whisper Base locaux déjà présents. Ni chmod global de
   l'annexe, ni copie de secrets, ni montage de toutes les données utilisateurs.
3. Une proposition de profil pour opérations courtes, une seule à la fois,
   initialement 2 vCPU/4 Gio, CPU/mémoire/PIDs/délai/temporaire réellement bornés.
   Le cœur du rendu peut utiliser beaucoup moins : un média synthétique passe
   sous 2 CPU/512 Mio, mais cela ne mesure pas les modèles. Les gros actifs et
   caches doivent être sur l'annexe avec réservation/quota et suppression des
   temporaires de l'opération après annulation/échec/délai, sans toucher les preuves.

Constats du 1er novembre : 6 CPU logiques, ~11 Gio de RAM, ~7,3 Gio MemAvailable
au premier contrôle ; principal 96 Gio dont 86 Gio utilisés (~90 %). Le chemin
annexe est inaccessible au compte courant et n'a pas été ouvert. Aucun modèle
n'a été téléchargé. Les 6 services actifs Tarjama étaient prêts, révision
`1a5c5236a931b5e3`. Aucune recette, protection ni limite administrée modifiée.

Mesure communiquée : 38,08 s de voix en 266,22 s de calcul à 2 vCPU/4 Gio,
chargement inclus, soit ~6,99 s de calcul/s de **voix**, pas par seconde de vidéo.
Elle ne mesure ni les trois clones, ni Whisper, le mixage ou le rendu complet.

Depuis cette demande, trois passages réels de Sirat ont été mixés avec les trois
prises Qwen déjà générées et entièrement décodés en conteneur borné. Les phrases
ne sont pas appariées et le test ne valide ni la synthèse ni Whisper : voir
`web/review/dubbing-real-audio-20261101/README.md` pour les chiffres. La recherche
du chemin de l'ancien rapport ne doit pas bloquer l'intégration ; seuls les actifs
et le profil effectifs manquent pour les mesures restantes.

## Campagne proposée après accès/profil autorisé

- Vérifier les actifs/versions et le mode de clonage du build llama.cpp : la
  référence audio seule peut différer du conditionnement audio+texte MLX.
- Geler plusieurs courts extraits distincts : phrase continue avec chiffres et
  noms ; formules islamiques et marques de respect ; pauses/silence initial ;
  cas bruité pour le VAD. Même texte et mêmes graines pour les trois candidates.
- Faire un premier essai borné avant tout élargissement : source ~15–30 s,
  une voix, au plus 15 min d'opération, arrêt sur OOM, disque, répétitions,
  alignement non fiable ou dégradation du service. Conserver tous les échecs.
- Si ce premier niveau passe, comparer les trois clones et deux autres extraits,
  sans projet utilisateur. Noter séparément chargement, synthèse, secondes de
  voix, alignement, recalage/rendu/mux, CPU-seconds, RSS pic, pic disque, et latence
  de l'application/charge des autres travaux avant/pendant/après.
- Une comparaison CPU 2/3/4 n'est possible qu'avec un plafond explicitement
  approuvé. Mesurer l'effet ; pas de présomption d'accélération linéaire ni de
  changement de quota par l'app. Modèle chaud et modèle froid sont deux cas.
- Qualifier reprise à chaque phase, annulation du groupe de processus, nettoyage,
  crash après sortie avant checkpoint, rejet d'un résultat après retouche, et
  disponibilité indépendante du premier MP4. Pas de génération d'une heure.

Les bibliothèques et tests locaux sont une préparation, pas une image moteur
qualifiée. Aucun raccord au courtier ni endpoint de génération activé. Ne pas
annoncer le doublage disponible, ni lancer les téléchargements de modèles ou
une dépense pour cette demande sans instruction distincte du propriétaire.
Les destinations réseau existantes ne doivent pas être élargies pour l'inférence
locale. L'administration prépare le profil ; l'agent Tarjama raccordera ensuite
le driver, les résultats privés et l'affichage des estimations sur les mesures.
