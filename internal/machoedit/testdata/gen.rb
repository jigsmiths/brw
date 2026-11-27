# Writes the hand-built Mach-O fixtures of the machoedit tests, the ones the
# toolchain can no longer build: 32 bit, big endian, other word sizes, dylib
# use commands and exact header padding. Run with brew's portable Ruby:
#
#   ruby -I <ruby-macho>/lib gen.rb <out dir>
#
# Layout of every file: header, load commands, zero padding up to the __text
# section at TEXT_OFFSET (the padding is the room the edits may use), the
# 8 bytes of __text, zeros up to 0x1000, then a 0x100 byte __LINKEDIT.
require "macho"
require "fileutils"

PAGE = 0x1000
LINKEDIT_SIZE = 0x100
FILE_SIZE = PAGE + LINKEDIT_SIZE

class Builder
  def initialize(is64:, big:, cpu:, sub:, filetype: MachO::Headers::MH_DYLIB, text_offset: 0x300, plist: nil)
    @is64 = is64
    @big = big
    @cpu = cpu
    @sub = sub
    @filetype = filetype
    @text_offset = text_offset
    @plist = plist
    @cmds = []
  end

  def l(*values) = values.pack((@big ? "L>" : "L<") * values.size)

  def q(value) = [value].pack(@big ? "Q>" : "Q<")

  def word(value) = @is64 ? q(value) : l(value)

  def align = @is64 ? 8 : 4

  def pad(string) = string + "\0" * ((-string.bytesize) % align)

  def segment(name, vmaddr, vmsize, fileoff, filesize, sections)
    header_size = @is64 ? 72 : 56
    section_size = @is64 ? 80 : 68
    body = l(@is64 ? 0x19 : 0x1, header_size + section_size * sections.size)
    body += name.ljust(16, "\0")
    body += word(vmaddr) + word(vmsize) + word(fileoff) + word(filesize)
    body += l(7, 5, sections.size, 0)
    sections.each do |sect, off, size|
      body += sect.ljust(16, "\0") + name.ljust(16, "\0")
      body += word(0x100 + off) + word(size) + l(off, 2, 0, 0, 0x80000400, 0, 0)
      body += l(0) if @is64
    end
    body
  end

  def dylib(cmd, name, version: 0x10000, marker: nil, flags: 0)
    header = marker ? 28 : 24
    size = (header + name.bytesize + 1 + align - 1) / align * align
    out = l(cmd, size, header, marker || 2, version, 0x10000)
    out += l(flags) if marker
    out + (name + "\0").ljust(size - header, "\0")
  end

  def rpath(path)
    size = (12 + path.bytesize + 1 + align - 1) / align * align
    l(0x8000001c, size, 12) + (path + "\0").ljust(size - 12, "\0")
  end

  def uuid(byte) = l(0x1b, 24) + [byte].pack("C") * 16

  def version_min(version) = l(0x24, 16, version, 0)

  def add(cmd) = @cmds << cmd

  def build
    sections = [["__text", @text_offset, 8]]
    sections << ["__info_plist", @text_offset + 8, @plist.bytesize] if @plist
    cmds = [segment("__TEXT", 0, PAGE, 0, PAGE, sections), segment("__LINKEDIT", PAGE, PAGE, PAGE, LINKEDIT_SIZE, [])] + @cmds
    sizeofcmds = cmds.sum(&:bytesize)
    magic = @is64 ? 0xfeedfacf : 0xfeedface
    header = l(magic, @cpu, @sub, @filetype, cmds.size, sizeofcmds, 0)
    header += l(0) if @is64
    data = header + cmds.join
    raise "commands do not fit below #{@text_offset}" if data.bytesize > @text_offset
    data = data.ljust(@text_offset, "\0") + "\xc3\x90\x90\x90\x90\x90\x90\x90".b
    data += @plist if @plist
    data.ljust(FILE_SIZE, "\0")
  end
end

CPU_I386 = 7
CPU_X86_64 = 0x01000007
CPU_PPC = 18
CPU_PPC64 = 0x01000012

def sample(out, name, **opts)
  b = Builder.new(**opts)
  b.add b.dylib(0xd, "/build/lib/libfoo.dylib", version: 0x20400)
  b.add b.dylib(0xc, "/usr/lib/libSystem.B.dylib", version: 0x514ee00)
  b.add b.dylib(0x80000018, "/build/lib/libweak.dylib")
  b.add b.rpath("/build/rp")
  b.add b.rpath("/build/rp2")
  b.add b.uuid(0xab)
  b.add b.version_min(0x000a0900)
  File.binwrite(File.join(out, name), b.build)
end

out = ARGV.fetch(0)
FileUtils.mkdir_p(out)

sample(out, "i386_le32.macho", is64: false, big: false, cpu: CPU_I386, sub: 3)
sample(out, "ppc_be32.macho", is64: false, big: true, cpu: CPU_PPC, sub: 0)
sample(out, "ppc64_be64.macho", is64: true, big: true, cpu: CPU_PPC64, sub: 0)
sample(out, "x86_64_le64.macho", is64: true, big: false, cpu: CPU_X86_64, sub: 3)
sample(out, "x86_64_bundle.macho", is64: true, big: false, cpu: CPU_X86_64, sub: 3, filetype: MachO::Headers::MH_BUNDLE)
sample(out, "x86_64_exec.macho", is64: true, big: false, cpu: CPU_X86_64, sub: 3, filetype: MachO::Headers::MH_EXECUTE)

plist = "<plist><dict><key>CFBundleIdentifier</key>\n<string> org.example.foo </string></dict></plist>"
sample(out, "x86_64_plist.macho", is64: true, big: false, cpu: CPU_X86_64, sub: 3, plist: plist)

# The load commands end exactly at the text section: no room for any growth.
tight = Builder.new(is64: true, big: false, cpu: CPU_X86_64, sub: 3, text_offset: 0x130)
tight.add tight.dylib(0xd, "/build/lib/libfoo.dylib")
File.binwrite(File.join(out, "x86_64_tight.macho"), tight.build)

# A dylib use command (a 28 byte header with the 0x1a741800 marker) and one of
# every other command that names a library.
use = Builder.new(is64: true, big: false, cpu: CPU_X86_64, sub: 3)
use.add use.dylib(0xd, "/build/lib/libfoo.dylib")
use.add use.dylib(0xc, "/build/lib/libuse.dylib", marker: 0x1a741800, flags: 1)
use.add use.dylib(0x80000018, "/build/lib/libweak.dylib")
use.add use.dylib(0x8000001f, "/build/lib/libreexport.dylib")
use.add use.dylib(0x20, "/build/lib/liblazy.dylib")
use.add use.dylib(0x80000023, "/build/lib/libupward.dylib")
use.add use.dylib(0xc, "/build/lib/libuse.dylib")
File.binwrite(File.join(out, "x86_64_use.macho"), use.build)

# A dylib without the LC_ID_DYLIB command.
noid = Builder.new(is64: true, big: false, cpu: CPU_X86_64, sub: 3)
noid.add noid.dylib(0xc, "/usr/lib/libSystem.B.dylib")
File.binwrite(File.join(out, "x86_64_noid.macho"), noid.build)

# Mixed byte orders and word sizes in one universal file.
machos = %w[i386_le32 ppc_be32 ppc64_be64].map { |n| MachO::MachOFile.new(File.join(out, "#{n}.macho")) }
MachO::FatFile.new_from_machos(*machos).write(File.join(out, "fat_mixed.macho"))
MachO::FatFile.new_from_machos(*machos, fat64: true).write(File.join(out, "fat64_mixed.macho"))
