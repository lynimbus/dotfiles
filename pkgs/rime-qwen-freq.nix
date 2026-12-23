{
  lib,
  stdenvNoCC,
  fetchurl,
  gzip,
}:

let
  # The release is the only source: it ships the distilled octagram grammar
  # qwen14b-zh-hans.gram plus the Qwen3-14B-calibrated extension dicts
  # (cs_ai, zhwiki, zhwiktionary, moegirl, web_slang, wanxiang_mixed and the
  # weighted rime_ice.en / rime_ice.en_ext tables), none of which is built
  # here. Version and the nine asset hashes are literals in this file; they
  # move together by hand (upstream keeps no changelog, releases are few, and
  # nix-update can only re-pair a single src hash with its URL, not nine).
  version = "0.4.1";
  release = "https://github.com/mizorewww/rime-qwen-freq/releases/download/v${version}";
  gramHash = "sha256-VWe3r3k0bkuNK6Nf7dKzSdLt7c9mFGxrdF0sZ7wgC8Y=";

  # The extension dicts go into share/rime-data/qwen/ so the user-dir mount
  # dict (modules/desktop/fcitx5/rime/rime_ice_qwen.dict.yaml) can reference
  # them as qwen/<name> without any chance of shadowing an upstream file. The
  # grammar stays at the top level because octagram resolves
  # grammar/language directly to <data_dir>/<language>.gram.
  dictHashes = {
    cs_ai = "sha256-5QckHTlsH44Pm9uB7FUkOF7RKhkaRfWWhLsx6fKzXcU=";
    moegirl = "sha256-fq0EFbzDHUXzJ4U87uKd02nhIUJ+eean5CoBoww4MS4=";
    "rime_ice.en" = "sha256-7xDwlRA9XwvFdbM8BjQSjWIgZO0n2xXbgI60WrW0cEY=";
    "rime_ice.en_ext" = "sha256-jettajLwmDuxK7vjSkQj4g/b8iYBRoWz4N+7lN9ooYI=";
    wanxiang_mixed = "sha256-jp7vrSPKnFjFRBVUXofJnVDKkBwE8lPikEic5zGQO0c=";
    web_slang = "sha256-A3H4x9EU3Li5fwh/HDaeU59OcQdzJpSL1D+tbUA2Xoo=";
    zhwiki = "sha256-ZQfGyhYu3X41ApIlvgMZuOh3PTFjmR1lEKqEd3IOC78=";
    zhwiktionary = "sha256-haJgVpPQ/UjPsWJ6uhuW6oTBH/m5QYUx8WudIoq4SAI=";
  };

  fetchAsset =
    name: hash:
    fetchurl {
      url = "${release}/${name}";
      inherit hash;
    };

  gram = fetchAsset "qwen14b-zh-hans.gram.gz" gramHash;

  dicts = lib.mapAttrs (name: hash: fetchAsset "${name}.dict.yaml.gz" hash) dictHashes;

  installDicts = lib.concatStringsSep "\n" (
    lib.mapAttrsToList (name: src: "gunzip -c ${src} > \"$data/qwen/${name}.dict.yaml\"") dicts
  );
in
stdenvNoCC.mkDerivation {
  pname = "rime-qwen-freq";
  inherit version;

  nativeBuildInputs = [ gzip ];

  dontConfigure = true;
  dontBuild = true;
  # fetchurl's unpack would spill every .gz's gunzipped name flat into the
  # build dir with no sourceRoot, and none of it is needed: installPhase
  # streams each .gz straight from its store path into the output layout.
  dontUnpack = true;

  installPhase = ''
    runHook preInstall

    data=$out/share/rime-data
    mkdir -p "$data/qwen"

    gunzip -c ${gram} > "$data/qwen14b-zh-hans.gram"
    chmod 0444 "$data/qwen14b-zh-hans.gram"

    ${installDicts}
    chmod 0444 "$data"/qwen/*.dict.yaml

    runHook postInstall
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck

    # octagram greps the header for "Rime::Grammar/" before it mmaps the
    # double-array trie; a truncated or still-gzipped file fails here first.
    grep -aq "Rime::Grammar/1.0" "$out/share/rime-data/qwen14b-zh-hans.gram"
    gzip -t ${gram}

    # Every dict must be a loadable yaml table: the `---`/`...` delimiters
    # bracket the dict header, and a broken decompression eats them.
    for f in "$out/share/rime-data/qwen"/*.dict.yaml; do
      grep -q "^---" "$f"
      grep -q "^\.\.\." "$f"
    done

    runHook postInstallCheck
  '';

  passthru.bump = null;

  meta = {
    description = "Offline Qwen3-14B-calibrated Rime extension dicts and octagram grammar";
    homepage = "https://github.com/mizorewww/rime-qwen-freq";
    changelog = "https://github.com/mizorewww/rime-qwen-freq/releases/tag/v${version}";
    license = lib.licenses.mit;
    platforms = lib.platforms.all;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
  };
}
