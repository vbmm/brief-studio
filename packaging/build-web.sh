#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
version=${BRIEF_VERSION:-0.6.1}
if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
    printf '%s\n' 'BRIEF_VERSION doit avoir le format 1.2.3.' >&2
    exit 1
fi

macos_min=12.0
# Go 1.27 requires macOS 13 even with an older linker target.
case $(go env GOVERSION) in
    go1.23.*|go1.24.*|go1.25.*|go1.26.*) ;;
    *)
        printf '%s\n' 'Utilise Go 1.23.x à 1.26.x pour produire les ZIP compatibles macOS 12.' >&2
        exit 1
        ;;
esac

out="$PWD/dist/web-$version"
mkdir -p "$out"
staging=$(mktemp -d)
trap 'rm -r "$staging"' EXIT

for target in darwin-arm64 darwin-amd64 windows-amd64 windows-arm64; do
    platform=${target%-*}
    cpu=${target#*-}
    binary=Brief-Studio-Web
    launcher=$binary
    cgo=0
    case $platform in
        darwin)
            label=macOS
            launcher=Ouvrir-Brief-Studio.command
            cgo=1
            ;;
        windows)
            label=Windows
            binary=$binary.exe
            launcher=$binary
            ;;
    esac
    case $cpu in
        amd64) architecture=x64 ;;
        arm64) architecture=ARM64 ;;
    esac
    folder="$staging/Brief-Studio-Web"
    mkdir "$folder"
    MACOSX_DEPLOYMENT_TARGET="$macos_min" CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -Werror=unguarded-availability-new" \
        CGO_ENABLED="$cgo" GOOS="$platform" GOARCH="$cpu" go build -trimpath \
        -ldflags="-s -w -X main.version=$version -X main.autoUpdates=on" -o "$folder/$binary" ./web
    if [ "$platform" = darwin ]; then
        declared_min=$(/usr/bin/vtool -show-build "$folder/$binary" | awk '$1 == "minos" { print $2 }')
        if [ "$declared_min" != "$macos_min" ]; then
            printf 'Cible macOS inattendue pour %s (%s, attendu %s).\n' "$target" "$declared_min" "$macos_min" >&2
            exit 1
        fi
        /usr/bin/codesign --force --sign - --identifier com.briefstudio.web "$folder/$binary"
        /usr/bin/codesign --verify --strict "$folder/$binary"
        cat > "$folder/$launcher" <<'EOF'
#!/bin/sh
cd "$(dirname "$0")" || exit 1
exec ./Brief-Studio-Web "$@"
EOF
        chmod +x "$folder/$launcher"
    fi
    cp LICENSE "$folder/LICENSE"
    cp web/ui/newsreader-OFL.txt "$folder/newsreader-OFL.txt"
    cat > "$folder/LISEZ-MOI.txt" <<EOF
Brief Studio Web $version · $label $architecture

1. Décompresse ce dossier, puis ouvre $launcher.
2. Ton navigateur affiche Brief Studio. Si besoin, copie l’adresse affichée
   dans la fenêtre de lancement dans la barre d’adresse du navigateur.
   Ouvre Bien démarrer pour les étapes guidées et les sources facultatives.
3. En séance, ouvre Nouveau brief. Choisis un fournisseur configuré dans
   Connexions IA (ChatGPT, Claude ou Gemini), ou Copier-coller · sans clé API.
   Dans ce dernier mode, prépare et relis le prompt, colle-le dans Claude
   ou Gemini, puis colle la réponse JSON dans Brief Studio.
   Lorsque le marché est fermé, Générer la synthèse utilise les dernières
   observations vérifiées.
4. Ouvre Sources pour les analyses de Stoic (salon public analysis) et les
   titres de Walter (@Deitaone).
   Rejoindre Stoic : https://discord.gg/the-stoictraders-1104484460981928038
   Après vérification, ouvre le salon public analysis :
   https://discord.com/channels/1104484460981928038/1288147789565661309
   Pour automatiser la lecture de Discord,
   utilise le jeton d’un bot autorisé à lire le salon. Avec ton compte membre,
   tu peux préparer un relevé JSON ou saisir un extrait dans Nouveau brief.
   Pour X, utilise le Bearer Token d’une application X ou importe un fichier.
   Sur Mac, tu peux aussi utiliser Actualiser Walter avec Bird si Bird est
   déjà configuré. Les étapes sont détaillées dans Bien démarrer.
5. Choisis Afficher le GEX public pour lire le relevé différé de FlashAlpha
   dans l’app lorsqu’il est disponible. Pour utiliser tes propres repères, importe
   le fichier dans Sources et choisis Avec GEX importé.
6. Dans Planification, choisis les jours, l’heure, le fuseau et le modèle.
   Autorise la génération automatique avec ton fournisseur connecté.
   Le lanceur doit rester ouvert et l’ordinateur éveillé.
7. Mises à jour télécharge les nouvelles versions stables de GitHub pendant
   que Brief Studio est ouvert. Quand la version est prête, relance le même
   lanceur pour l’appliquer. Tu peux désactiver ce mode ou vérifier manuellement.

Garde la fenêtre de lancement ouverte. Ferme-la pour arrêter l’app.
Le Trousseau macOS ou la protection Windows conserve les accès sous ton
compte utilisateur. Une nouvelle version Mac signée ad hoc peut demander
de configurer les accès à nouveau. Gère tes accès dans Connexions IA.
La bibliothèque reste sur cet ordinateur. Un export HTML se lit hors ligne.

Les cotations sont différées. Une connexion Internet est nécessaire pour
collecter les données et utiliser le fournisseur ou le chat choisi.

Guide de configuration : https://github.com/vbmm/brief-studio#connecter-ses-sources-personnelles
EOF
    archive="Brief-Studio-$version-Web-$label-$architecture.zip"
    (cd "$staging" && zip -q -X -r "$archive" Brief-Studio-Web)
    mv "$staging/$archive" "$out/$archive"
    (cd "$out" && shasum -a 256 "$archive" > "$archive.sha256")
    rm -r "$folder"
    printf '%s\n' "$out/$archive"
done
