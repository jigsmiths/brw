# Records what brew's ruby-macho does to each fixture, as expected.json for the
# machoedit tests. Run with brew's portable Ruby, which only reads:
#
#   ruby -I <ruby-macho>/lib expect.rb <fixture dir> <expected.json> <work dir>
#
# Each case is a fixture, optional byte patches (applied before the file is
# opened), and operations run in order on one open file. A "codesign" step
# writes the file, calls MachO.codesign! on it as brew's change_dylib_id step
# does and opens it again.
require "macho"
require "json"
require "digest"
require "fileutils"

fixtures, expected, work = ARGV
RUN = File.join(work, "libfoo.dylib")
FileUtils.mkdir_p(work)

def op_id(value, strict: true) = { "op" => "id", "value" => value, "strict" => strict }

def op_name(old, new, strict: true) = { "op" => "install_name", "old" => old, "new" => new, "strict" => strict }

def op_rpath(old, new, strict: true, uniq: false, last: false)
  { "op" => "change_rpath", "old" => old, "new" => new, "strict" => strict, "uniq" => uniq, "last" => last }
end

def op_add(path, strict: true) = { "op" => "add_rpath", "path" => path, "strict" => strict }

def op_del(path, strict: true, uniq: false, last: false)
  { "op" => "delete_rpath", "path" => path, "strict" => strict, "uniq" => uniq, "last" => last }
end

SIGN = { "op" => "codesign" }.freeze

def apply(file, op)
  strict = { strict: op["strict"] }
  case op["op"]
  when "id" then file.change_dylib_id(op["value"], strict)
  when "install_name" then file.change_install_name(op["old"], op["new"], strict)
  when "change_rpath" then file.change_rpath(op["old"], op["new"], strict.merge(uniq: op["uniq"], last: op["last"]))
  when "add_rpath" then file.add_rpath(op["path"], strict)
  when "delete_rpath" then file.delete_rpath(op["path"], strict.merge(uniq: op["uniq"], last: op["last"]))
  when "codesign"
    file.write!
    MachO.codesign!(RUN)
    return MachO.open(RUN)
  end
  file
end

def patch(data, muts)
  muts.each do |m|
    if m["truncate"]
      data = data.byteslice(0, m["truncate"])
    elsif m["append"]
      data += [m["append"]].pack("H*")
    else
      bytes = [m["hex"]].pack("H*")
      data[m["at"], bytes.bytesize] = bytes
    end
  end
  data
end

def slices(file) = file.is_a?(MachO::FatFile) ? file.machos : [file]

def run(c, fixtures)
  data = patch(File.binread(File.join(fixtures, "#{c['fixture']}.macho")).b, c["mutate"] || [])
  File.binwrite(RUN, data)
  file = MachO.open(RUN)
  c["ops"].each { |op| file = apply(file, op) }
  out = file.serialize
  info = slices(file).map { |m| { "ncmds" => m.ncmds, "sizeofcmds" => m.sizeofcmds } }
  { "ok" => true, "sha256" => Digest::SHA256.hexdigest(out), "size" => out.bytesize, "dylib_id" => (file.dylib_id unless slices(file).first.dylib? && slices(file).first.command(:LC_ID_DYLIB).empty?),
    "dylibs" => file.linked_dylibs, "rpaths" => file.rpaths, "slices" => info }
rescue StandardError => e
  { "ok" => false, "class" => e.class.name, "message" => e.message.gsub(RUN, "{path}") }
end

cases = []
add = ->(name, fixture, ops = [], mutate = []) { cases << { "name" => name, "fixture" => fixture, "ops" => ops, "mutate" => mutate } }

dylibs = %w[arm64 x86_64 fat fat64 fat_norpath arm64_runtime arm64_pad0 i386_le32 ppc_be32 ppc64_be64 x86_64_le64
            fat_mixed fat64_mixed x86_64_plist x86_64_bundle x86_64_use]
long = "/opt/homebrew/Cellar/foo/1.2.3/lib/libfoo.1.dylib"

dylibs.each do |f|
  add.("#{f}: no ops", f)
  add.("#{f}: id", f, [op_id("/new/lib/libfoo.dylib")])
  add.("#{f}: id long", f, [op_id(long)])
  add.("#{f}: id too long", f, [op_id("/x" * 2000)])
  add.("#{f}: id same", f, [op_id("/build/lib/libfoo.dylib")])
  add.("#{f}: id then sign", f, [op_id(long), SIGN])
  add.("#{f}: sign", f, [SIGN])
  add.("#{f}: sign twice", f, [SIGN, SIGN])
  add.("#{f}: install name", f, [op_name("/usr/lib/libSystem.B.dylib", "/new/libSystem.dylib")])
  add.("#{f}: install name unknown", f, [op_name("/nope", "/x")])
  add.("#{f}: install name unknown lenient", f, [op_name("/nope", "/x", strict: false)])
  add.("#{f}: add rpath", f, [op_add("/added/rp")])
  add.("#{f}: add existing rpath", f, [op_add("/build/rp")])
  add.("#{f}: change rpath", f, [op_rpath("/build/rp", "/changed/rp/with/a/longer/name")])
  add.("#{f}: change rpath uniq", f, [op_rpath("/build/rp", "/changed", uniq: true)])
  add.("#{f}: change rpath last", f, [op_rpath("/build/rp", "/changed", last: true)])
  add.("#{f}: change rpath uniq and last", f, [op_rpath("/build/rp", "/changed", uniq: true, last: true)])
  add.("#{f}: change rpath unknown", f, [op_rpath("/nope", "/x")])
  add.("#{f}: delete rpath", f, [op_del("/build/rp")])
  add.("#{f}: delete rpath last", f, [op_del("/build/rp", last: true)])
  add.("#{f}: delete rpath uniq", f, [op_del("/build/rp", uniq: true)])
  add.("#{f}: delete rpath lenient", f, [op_del("/nope", strict: false)])
  add.("#{f}: delete rpath strict", f, [op_del("/nope")])
  add.("#{f}: relocate", f, [op_id(long), op_name("/usr/lib/libSystem.B.dylib", "/new/libSystem.dylib", strict: false),
                              op_rpath("/build/rp", "/opt/homebrew/lib", strict: false), op_del("/build/rp2", last: true, strict: false), SIGN])
end

# Slices that lack the change: strict fails, lenient skips them.
%w[fat_norpath].each do |f|
  add.("#{f}: add rpath lenient", f, [op_add("/build/rp", strict: false)])
  add.("#{f}: change rpath lenient", f, [op_rpath("/build/rp", "/changed", strict: false)])
  add.("#{f}: delete rpath lenient present in one", f, [op_del("/build/rp", strict: false)])
  add.("#{f}: delete rpath strict present in one", f, [op_del("/build/rp")])
  add.("#{f}: delete rpath lenient then sign", f, [op_del("/build/rp", strict: false), SIGN])
end

# A change no slice of the file can take.
add.("fat: lenient unknown", "fat", [op_rpath("/nope", "/x", strict: false)])
add.("fat: lenient unknown id after change", "fat", [op_id(long), op_name("/nope", "/x", strict: false)])

# Files that are not dylibs: the id change does nothing, the signing still happens.
%w[exe_arm64 x86_64_exec].each do |f|
  add.("#{f}: id", f, [op_id("/new/lib/libfoo.dylib")])
  add.("#{f}: id then sign", f, [op_id("/new/lib/libfoo.dylib"), SIGN])
  add.("#{f}: sign", f, [SIGN])
  add.("#{f}: install name", f, [op_name("/usr/lib/libSystem.B.dylib", "/opt/homebrew/lib/libSystem.dylib")])
  add.("#{f}: install name long", f, [op_name("/usr/lib/libSystem.B.dylib", long)])
end
add.("x86_64_noid: id", "x86_64_noid", [op_id("/new/lib/libfoo.dylib")])
add.("x86_64_noid: sign", "x86_64_noid", [SIGN])

# Hand built layouts: the dylib use command, exact header room.
add.("use: install name", "x86_64_use", [op_name("/build/lib/libuse.dylib", "/new/libuse.dylib")])
add.("use: install name weak", "x86_64_use", [op_name("/build/lib/libweak.dylib", "/new/libweak.dylib")])
add.("use: install name reexport", "x86_64_use", [op_name("/build/lib/libreexport.dylib", "/new/libreexport.dylib")])
add.("use: install name lazy", "x86_64_use", [op_name("/build/lib/liblazy.dylib", "/new/liblazy.dylib")])
add.("use: install name upward", "x86_64_use", [op_name("/build/lib/libupward.dylib", "/new/libupward.dylib")])
%w[/build/lib/libfoo.dylib /build/lib/libfoo.dylibX].each do |name|
  add.("tight: id #{name.bytesize}", "x86_64_tight", [op_id(name)])
end
add.("tight: id shorter", "x86_64_tight", [op_id("/f.dylib")])
add.("tight: sign", "x86_64_tight", [SIGN])
add.("tight: id shorter then sign", "x86_64_tight", [op_id("/f.dylib"), SIGN])
add.("tight: add rpath", "x86_64_tight", [op_add("/x")])

# The linker's own padding: 32 spare bytes.
[55, 56].each do |n|
  add.("pad0: id of #{n} bytes", "arm64_pad0", [op_id("/" + "a" * (n - 1))])
  add.("pad0: id of #{n} bytes then sign", "arm64_pad0", [op_id("/" + "a" * (n - 1)), SIGN])
end

# Files ruby-macho refuses.
add.("not a macho", "arm64", [], [{ "at" => 0, "hex" => "74657874" }])
add.("short magic", "arm64", [], [{ "truncate" => 3 }])
add.("short header", "arm64", [], [{ "truncate" => 27 }])
add.("short 64 bit header", "arm64", [], [{ "truncate" => 31 }])
add.("short commands", "arm64", [], [{ "truncate" => 100 }])
add.("unknown cpu", "arm64", [], [{ "at" => 4, "hex" => "0b0000ff" }])
add.("unknown cpu subtype", "arm64", [], [{ "at" => 8, "hex" => "63000000" }])
add.("unknown filetype", "arm64", [], [{ "at" => 12, "hex" => "ff000000" }])
add.("zero filetype", "arm64", [], [{ "at" => 12, "hex" => "00000000" }])
add.("unknown command", "arm64", [], [{ "at" => 32, "hex" => "77000000" }])
add.("unaligned command size", "arm64", [], [{ "at" => 36, "hex" => "e9000000" }])
add.("command size too big", "arm64", [], [{ "at" => 36, "hex" => "00ff0000" }])
add.("command too small", "arm64", [], [{ "at" => 36, "hex" => "04000000" }])
add.("more commands than fit", "arm64", [], [{ "at" => 16, "hex" => "ff000000" }])
add.("sizeofcmds past the file", "arm64", [], [{ "at" => 20, "hex" => "ffffff00" }])
add.("fat: zero archs", "fat", [], [{ "at" => 4, "hex" => "00000000" }])
add.("fat: java class", "fat", [], [{ "at" => 4, "hex" => "00000031" }])
add.("fat: cpu mismatch", "fat", [], [{ "at" => 8, "hex" => "01000007" }])
add.("fat: subtype mismatch", "fat", [], [{ "at" => 12, "hex" => "00000002" }])
add.("fat: truncated header", "fat", [], [{ "truncate" => 7 }])
add.("fat: bad slice", "fat", [], [{ "at" => 16384, "hex" => "74657874" }])
add.("fat64: cpu mismatch", "fat64", [], [{ "at" => 8, "hex" => "01000007" }])

# A dylib whose first command's string offset is wrong. The arm64 fixture's
# LC_ID_DYLIB starts at 32 + 232 + 72 = 336.
add.("lcstr offset below the header", "arm64", [], [{ "at" => 344, "hex" => "04000000" }])
add.("lcstr offset past the command", "arm64", [], [{ "at" => 344, "hex" => "30000000" }])
add.("lcstr without a terminator", "arm64", [],
     [{ "at" => 360, "hex" => "ffffffffffffffffffffffffffffffffffffffffffffffff" }])

# A signature that is not at the end of the file, and a signed file with
# trailing data.
add.("sign: signature not last", "arm64", [SIGN], [{ "truncate" => 16780 }])
add.("sign: trailing zeros", "arm64", [SIGN], [{ "append" => "00" * 15 }])
add.("sign: too much trailing data", "arm64", [SIGN], [{ "append" => "00" * 16 }])
add.("sign: trailing garbage", "arm64", [SIGN], [{ "append" => "01" }])

results = cases.map { |c| c.merge("result" => run(c, fixtures)) }
File.write(expected, JSON.pretty_generate(results))
puts "#{results.size} cases, #{results.count { |r| r['result']['ok'] }} ok"
