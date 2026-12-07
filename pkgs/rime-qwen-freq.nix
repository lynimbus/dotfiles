{
  lib,
  stdenvNoCC,
  fetchurl,
  gzip,
  # The release is the only source: it ships the distilled octagram grammar
  # qwen14b-zh-hans.gram plus the Qwen3-14B-calibrated extension dicts
  # (cs_ai, zhwiki, zhwiktionary, moegirl, web_slang, wanxiang_mixed and the
  # weighted rime_ice.en / rime_ice.en_ext tables), none of which is built
  # here. Version and the nine asset hashes are literals in this file; they
  # move together by hand (upstream keeps no changelog, releases are few, and
  # nix-update can only re-pair a single src hash with its URL, not nine).
  version ? "0.4.1",
  gramHash ? "sha256-VWe3r3k0bkuNK6Nf7dKzSdLt7c9mFGxrdF0sZ7wgC8Y=",
  csAiHash ? "sha256-5QckHTlsH44Pm9uB7FUkOF7RKhkaRfWWhLsx6fKzXcU=",
  moegirlHash ? "sha256-fq0EFbzDHUXzJ4U87uKd02nhIUJ+eean5CoBoww4MS4=",
  enHash ? "sha256-7xDwlRA9XwvFdbM8BjQSjWIgZO0n2xXbgI60WrW0cEY=",
  enExtHash ? "sha256-jettajLwmDuxK7vjSkQj4g/b8iYBRoWz4N+7lN9ooYI=",
  wanxiangMixedHash ? "sha256-jp7vrSPKnFjFRBVUXofJnVDKkBwE8lPikEic5zGQO0c=",
  webSlangHash ? "sha256-A3H4x9EU3Li5fwh/HDaeU59OcQdzJpSL1D+tbUA2Xoo=",
  zhwikiHash ? "sha256-ZQfGyhYu3X41ApIlvgMZuOh3PTFjmR1lEKqEd3IOC78=",
  zhwiktionaryHash ? "sha256-haJgVpPQ/UjPsWJ6uhuW6oTBH/m5QYUx8WudIoq4SAI=",
}:

let
  release = "https://github.com/mizorewww/rime-qwen-freq/releases/download/v${version}";

  fetchAsset =
    name: hash:
    fetchurl {
      url = "${release}/${name}";
      inherit hash;
    };

  gram = fetchAsset "qwen14b-zh-hans.gram.gz" gramHash;

  # The extension dicts go into share/rime-data/qwen/ so the user-dir mount
  # dict (modules/desktop/fcitx5/rime/rime_ice_qwen.dict.yaml) can reference
  # them as qwen/<name> without any chance of shadowing an upstream file. The
  # grammar stays at the top level because octagram resolves
  # grammar/language directly to <data_dir>/<language>.gram. The rime_ice.en
  # names carry a dot, unbreakable as Nix attrsets, so the table files keep
  # upstream names while the attrs use dashes.
  fetchDict =
    name: hash:
    fetchurl {
      url = "${release}/${lib.replaceStrings [ "-" ] [ "." ] name}.dict.yaml.gz";
      inherit hash;
    };

  dictNames = [
    "cs_ai"
    "moegirl"
    "rime_ice-en"
    "rime_ice-en_ext"
    "wanxiang_mixed"
    "web_slang"
    "zhwiki"
    "zhwiktionary"
  ];

  dictHashes = {
    cs_ai = csAiHash;
    moegirl = moegirlHash;
    rime_ice-en = enHash;
    rime_ice-en_ext = enExtHash;
    wanxiang_mixed = wanxiangMixedHash;
    web_slang = webSlangHash;
    zhwiki = zhwikiHash;
    zhwiktionary = zhwiktionaryHash;
  };

  dicts = lib.listToAttrs (
    map (name: lib.nameValuePair name (fetchDict name dictHashes.${name})) dictNames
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

    gunzip -c ${dicts.cs_ai} > "$data/qwen/cs_ai.dict.yaml"
    gunzip -c ${dicts.moegirl} > "$data/qwen/moegirl.dict.yaml"
    gunzip -c ${dicts.rime_ice-en} > "$data/qwen/rime_ice.en.dict.yaml"
    gunzip -c ${dicts.rime_ice-en_ext} > "$data/qwen/rime_ice.en_ext.dict.yaml"
    gunzip -c ${dicts.wanxiang_mixed} > "$data/qwen/wanxiang_mixed.dict.yaml"
    gunzip -c ${dicts.web_slang} > "$data/qwen/web_slang.dict.yaml"
    gunzip -c ${dicts.zhwiki} > "$data/qwen/zhwiki.dict.yaml"
    gunzip -c ${dicts.zhwiktionary} > "$data/qwen/zhwiktionary.dict.yaml"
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
