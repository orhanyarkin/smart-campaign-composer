# Tests for the README demo (NFR-OPS-09, D-30): the GIF the README opens with, and the
# rule that only a person records it, never CI.
# shellcheck shell=bash

demo_gif="docs/media/demo.gif"

# gif_seconds prints how long a GIF plays once, from the delays of its frames. It walks
# the blocks of the file (GIF89a: the header, the color tables, the extensions and the
# images, each image's data in sub-blocks), so a byte inside the image data is never
# read as a delay.
gif_seconds() {
  perl -0777 -ne '
    my $p = 13;
    my $flags = ord substr($_, 10, 1);
    $p += 3 * 2 ** (($flags & 7) + 1) if $flags & 0x80;
    my $centis = 0;
    my $skip_sub_blocks = sub {
      my $n;
      while (($n = ord substr($_, $p, 1)) != 0) { $p += $n + 1 }
      $p++;
    };
    while ($p < length) {
      my $b = ord substr($_, $p, 1);
      if ($b == 0x3B) { last }
      elsif ($b == 0x21) {
        # An extension: a graphic control extension (0xF9) holds the delay that follows.
        my $label = ord substr($_, $p + 1, 1);
        $p += 2;
        $centis += unpack("v", substr($_, $p + 2, 2)) if $label == 0xF9;
        $skip_sub_blocks->();
      } elsif ($b == 0x2C) {
        # An image: its descriptor, its own color table if any, the LZW code size, data.
        my $local = ord substr($_, $p + 9, 1);
        $p += 10;
        $p += 3 * 2 ** (($local & 7) + 1) if $local & 0x80;
        $p++;
        $skip_sub_blocks->();
      } else { die "not a GIF block at byte $p\n" }
    }
    printf "%.1f\n", $centis / 100;
  ' "$1"
}

# readme_sh_blocks prints the lines of every ```sh block in a README: the blocks
# scripts/readme-commands runs in CI.
readme_sh_blocks() {
  awk '/^```sh$/ { in_block = 1; next } /^```/ { in_block = 0 } in_block { print }' "$1"
}

# make_target prints a Makefile target's line and its recipe.
make_target() {
  awk -v target="$1" '
    $0 ~ "^" target ":" { in_target = 1; print; next }
    in_target && /^\t/ { print; next }
    { in_target = 0 }
  ' "$2"
}

# Covers: NFR-OPS-09
test_readme_opens_with_the_demo_gif_within_budget() {
  local first_image bytes seconds tmp
  # The walker first reads a GIF of known length: two frames of 0.5 and 1.3 s.
  tmp="$(new_temp_dir)"
  {
    printf 'GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff'
    printf '\x21\xf9\x04\x00\x32\x00\x00\x00'
    printf '\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02\x44\x01\x00'
    printf '\x21\xf9\x04\x00\x82\x00\x00\x00'
    printf '\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02\x44\x01\x00\x3b'
  } >"$tmp/known.gif"
  assert_eq "1.8" "$(gif_seconds "$tmp/known.gif")" "the walker's length of a known GIF"

  first_image="$(grep -m1 -oE '!\[[^]]*\]\([^)]+\)' README.md | sed -E 's/.*\(([^)]+)\)$/\1/')"
  assert_eq "$demo_gif" "$first_image" "the README's first image"
  [[ -f "$demo_gif" ]] || fail "$demo_gif is missing"
  assert_eq "GIF89a" "$(head -c 6 "$demo_gif")" "$demo_gif is not a GIF"

  bytes="$(wc -c <"$demo_gif")"
  ((bytes <= 5000000)) || fail "$demo_gif is $bytes bytes, over the 5 MB budget"
  seconds="$(gif_seconds "$demo_gif")"
  awk -v s="$seconds" 'BEGIN { exit !(s >= 30 && s <= 60) }' ||
    fail "$demo_gif plays for $seconds s, not 30 to 60 s"
}

# Covers: NFR-OPS-09
test_demo_is_recorded_only_by_hand() {
  local target
  # CI, its README run and make verify never record: a take on the real API spends
  # money, and a take on the demo LLM is not the demo.
  assert_not_contains "$(cat .github/workflows/ci.yml)" "demo"
  assert_not_contains "$(readme_sh_blocks README.md)" "make demo"
  for target in verify smoke test e2e screenshots; do
    assert_not_contains "$(make_target "$target" Makefile)" "demo" "make $target reaches the demo"
  done
  [[ -n "$(make_target demo Makefile)" ]] || fail "the Makefile has no demo target"
  # Its own profile keeps the recorder out of docker compose up.
  assert_contains "$(awk '/^  demo:/ { on = 1; next } on && /^  [a-z]/ { on = 0 } on' compose.yaml)" \
    "profiles: [demo]"
}
