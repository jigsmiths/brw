# Generates ../../props_gen.go from the Ruby that brew ships: every \p{...} name Ruby accepts and the
# POSIX bracket classes, as code point ranges.
# Run: portable-ruby props.rb > ../../props_gen.go
SURROGATES = (0xD800..0xDFFF)
CANDIDATES = File.readlines(File.join(__dir__, "names.txt"), chomp: true)

EXTRAS = %w[
  Alphabetic Lowercase Uppercase Cased Case_Ignorable Changes_When_Lowercased Changes_When_Uppercased
  Changes_When_Titlecased Changes_When_Casefolded Changes_When_Casemapped Math ID_Start ID_Continue
  XID_Start XID_Continue Grapheme_Base Grapheme_Extend Default_Ignorable_Code_Point Emoji
  Emoji_Presentation Emoji_Modifier Emoji_Modifier_Base Emoji_Component Extended_Pictographic Assigned Any
  Grapheme_Cluster_Break=Prepend Grapheme_Cluster_Break=CR Grapheme_Cluster_Break=LF
  Grapheme_Cluster_Break=Control Grapheme_Cluster_Break=Extend Grapheme_Cluster_Break=Regional_Indicator
  Grapheme_Cluster_Break=SpacingMark Grapheme_Cluster_Break=L Grapheme_Cluster_Break=V
  Grapheme_Cluster_Break=T Grapheme_Cluster_Break=LV Grapheme_Cluster_Break=LVT Grapheme_Cluster_Break=ZWJ
  Indic_Conjunct_Break=Linker Indic_Conjunct_Break=Consonant Indic_Conjunct_Break=Extend
  Unknown Common Inherited Cn Cs Co LC Cased_Letter Combining_Mark Alnum Alpha Blank Cntrl Digit Graph
  Lower Print Punct Space Upper XDigit Word ASCII In_No_Block
  Letter Mark Number Symbol Separator Other Punctuation Control Format Surrogate Private_Use Unassigned
  Uppercase_Letter Lowercase_Letter Titlecase_Letter Modifier_Letter Other_Letter Nonspacing_Mark
  Spacing_Mark Enclosing_Mark Decimal_Number Letter_Number Other_Number Connector_Punctuation
  Dash_Punctuation Open_Punctuation Close_Punctuation Initial_Punctuation Final_Punctuation
  Other_Punctuation Math_Symbol Currency_Symbol Modifier_Symbol Other_Symbol Space_Separator
  Line_Separator Paragraph_Separator
]

AGES = %w[1.1 2.0 2.1 3.0 3.1 3.2 4.0 4.1 5.0 5.1 5.2 6.0 6.1 6.2 6.3 7.0 8.0 9.0 10.0 11.0 12.0 12.1 13.0 14.0
          15.0 15.1 16.0 17.0]

BLOCKS = [
  "Basic Latin", "Latin-1 Supplement", "Latin Extended-A", "Latin Extended-B", "IPA Extensions",
  "Spacing Modifier Letters", "Combining Diacritical Marks", "Greek and Coptic", "Greek", "Cyrillic",
  "Cyrillic Supplement", "Armenian", "Hebrew", "Arabic", "Syriac", "Arabic Supplement", "Thaana", "NKo",
  "Samaritan", "Mandaic", "Syriac Supplement", "Arabic Extended-B", "Arabic Extended-A", "Devanagari",
  "Bengali", "Gurmukhi", "Gujarati", "Oriya", "Tamil", "Telugu", "Kannada", "Malayalam", "Sinhala", "Thai",
  "Lao", "Tibetan", "Myanmar", "Georgian", "Hangul Jamo", "Ethiopic", "Ethiopic Supplement", "Cherokee",
  "Unified Canadian Aboriginal Syllabics", "Ogham", "Runic", "Tagalog", "Hanunoo", "Buhid", "Tagbanwa",
  "Khmer", "Mongolian", "Unified Canadian Aboriginal Syllabics Extended", "Limbu", "Tai Le",
  "New Tai Lue", "Khmer Symbols", "Buginese", "Tai Tham", "Combining Diacritical Marks Extended",
  "Balinese", "Sundanese", "Batak", "Lepcha", "Ol Chiki", "Cyrillic Extended-C", "Georgian Extended",
  "Sundanese Supplement", "Vedic Extensions", "Phonetic Extensions", "Phonetic Extensions Supplement",
  "Combining Diacritical Marks Supplement", "Latin Extended Additional", "Greek Extended",
  "General Punctuation", "Superscripts and Subscripts", "Currency Symbols",
  "Combining Diacritical Marks for Symbols", "Combining Marks for Symbols", "Letterlike Symbols",
  "Number Forms", "Arrows", "Mathematical Operators", "Miscellaneous Technical", "Control Pictures",
  "Optical Character Recognition", "Enclosed Alphanumerics", "Box Drawing", "Block Elements",
  "Geometric Shapes", "Miscellaneous Symbols", "Dingbats", "Miscellaneous Mathematical Symbols-A",
  "Supplemental Arrows-A", "Braille Patterns", "Supplemental Arrows-B",
  "Miscellaneous Mathematical Symbols-B", "Supplemental Mathematical Operators",
  "Miscellaneous Symbols and Arrows", "Glagolitic", "Latin Extended-C", "Coptic", "Georgian Supplement",
  "Tifinagh", "Ethiopic Extended", "Cyrillic Extended-A", "Supplemental Punctuation",
  "CJK Radicals Supplement", "Kangxi Radicals", "Ideographic Description Characters",
  "CJK Symbols and Punctuation", "Hiragana", "Katakana", "Bopomofo", "Hangul Compatibility Jamo",
  "Kanbun", "Bopomofo Extended", "CJK Strokes", "Katakana Phonetic Extensions",
  "Enclosed CJK Letters and Months", "CJK Compatibility", "CJK Unified Ideographs Extension A",
  "Yijing Hexagram Symbols", "CJK Unified Ideographs", "Yi Syllables", "Yi Radicals", "Lisu", "Vai",
  "Cyrillic Extended-B", "Bamum", "Modifier Tone Letters", "Latin Extended-D", "Syloti Nagri",
  "Common Indic Number Forms", "Phags-pa", "Saurashtra", "Devanagari Extended", "Kayah Li", "Rejang",
  "Hangul Jamo Extended-A", "Javanese", "Myanmar Extended-B", "Cham", "Myanmar Extended-A", "Tai Viet",
  "Meetei Mayek Extensions", "Ethiopic Extended-A", "Latin Extended-E", "Cherokee Supplement",
  "Meetei Mayek", "Hangul Syllables", "Hangul Jamo Extended-B", "High Surrogates",
  "High Private Use Surrogates", "Low Surrogates", "Private Use Area", "Private Use",
  "CJK Compatibility Ideographs", "Alphabetic Presentation Forms", "Arabic Presentation Forms-A",
  "Variation Selectors", "Vertical Forms", "Combining Half Marks", "CJK Compatibility Forms",
  "Small Form Variants", "Arabic Presentation Forms-B", "Halfwidth and Fullwidth Forms", "Specials",
  "Linear B Syllabary", "Linear B Ideograms", "Aegean Numbers", "Ancient Greek Numbers",
  "Ancient Symbols", "Phaistos Disc", "Lycian", "Carian", "Coptic Epact Numbers", "Old Italic", "Gothic",
  "Old Permic", "Ugaritic", "Old Persian", "Deseret", "Shavian", "Osmanya", "Osage", "Elbasan",
  "Caucasian Albanian", "Vithkuqi", "Todhri", "Linear A", "Latin Extended-F", "Cypriot Syllabary",
  "Imperial Aramaic", "Palmyrene", "Nabataean", "Hatran", "Phoenician", "Lydian", "Meroitic Hieroglyphs",
  "Meroitic Cursive", "Kharoshthi", "Old South Arabian", "Old North Arabian", "Manichaean", "Avestan",
  "Inscriptional Parthian", "Inscriptional Pahlavi", "Psalter Pahlavi", "Old Turkic", "Old Hungarian",
  "Hanifi Rohingya", "Garay", "Rumi Numeral Symbols", "Yezidi", "Arabic Extended-C", "Old Sogdian",
  "Sogdian", "Old Uyghur", "Chorasmian", "Elymaic", "Brahmi", "Kaithi", "Sora Sompeng", "Chakma",
  "Mahajani", "Sharada", "Sinhala Archaic Numbers", "Khojki", "Multani", "Khudawadi", "Grantha", "Newa",
  "Tirhuta", "Siddham", "Modi", "Mongolian Supplement", "Takri", "Myanmar Extended-C", "Ahom", "Dogra",
  "Warang Citi", "Dives Akuru", "Nandinagari", "Zanabazar Square", "Soyombo",
  "Unified Canadian Aboriginal Syllabics Extended-A", "Pau Cin Hau", "Devanagari Extended-A",
  "Sunuwar", "Bhaiksuki", "Marchen", "Masaram Gondi", "Gunjala Gondi", "Tolong Siki", "Makasar", "Kawi",
  "Lisu Supplement", "Tamil Supplement", "Cuneiform", "Cuneiform Numbers and Punctuation",
  "Early Dynastic Cuneiform", "Cypro-Minoan", "Egyptian Hieroglyphs",
  "Egyptian Hieroglyph Format Controls", "Egyptian Hieroglyphs Extended-A", "Anatolian Hieroglyphs",
  "Gurung Khema", "Bamum Supplement", "Mro", "Tangsa", "Bassa Vah", "Pahawh Hmong", "Kirat Rai",
  "Medefaidrin", "Beria Erfe", "Miao", "Ideographic Symbols and Punctuation", "Tangut",
  "Tangut Components", "Khitan Small Script", "Tangut Supplement", "Tangut Components Supplement",
  "Kana Extended-B", "Kana Supplement", "Kana Extended-A", "Small Kana Extension", "Nushu", "Duployan",
  "Shorthand Format Controls", "Symbols for Legacy Computing Supplement", "Miscellaneous Symbols Supplement",
  "Byzantine Musical Symbols", "Musical Symbols", "Ancient Greek Musical Notation", "Kaktovik Numerals",
  "Mayan Numerals", "Tai Xuan Jing Symbols", "Counting Rod Numerals", "Mathematical Alphanumeric Symbols",
  "Sutton SignWriting", "Latin Extended-G", "Glagolitic Supplement", "Cyrillic Extended-D",
  "Nyiakeng Puachue Hmong", "Toto", "Wancho", "Nag Mundari", "Ol Onal", "Ethiopic Extended-B",
  "Mende Kikakui", "Adlam", "Indic Siyaq Numbers", "Ottoman Siyaq Numbers",
  "Arabic Mathematical Alphabetic Symbols", "Mahjong Tiles", "Domino Tiles", "Playing Cards",
  "Enclosed Alphanumeric Supplement", "Enclosed Ideographic Supplement",
  "Miscellaneous Symbols and Pictographs", "Emoticons", "Ornamental Dingbats", "Transport and Map Symbols",
  "Alchemical Symbols", "Geometric Shapes Extended", "Supplemental Arrows-C",
  "Supplemental Symbols and Pictographs", "Chess Symbols", "Symbols and Pictographs Extended-A",
  "Symbols for Legacy Computing", "Tai Yo", "Sidetic", "Tulu-Tigalari",
  "CJK Unified Ideographs Extension B", "CJK Unified Ideographs Extension C",
  "CJK Unified Ideographs Extension D", "CJK Unified Ideographs Extension E",
  "CJK Unified Ideographs Extension F", "CJK Unified Ideographs Extension I",
  "CJK Compatibility Ideographs Supplement", "CJK Unified Ideographs Extension G",
  "CJK Unified Ideographs Extension H", "CJK Unified Ideographs Extension J", "Tags",
  "Variation Selectors Supplement", "Supplementary Private Use Area-A", "Supplementary Private Use Area-B",
  "Combining Diacritical Marks Extended", "Latin Extended Additional", "Miscellaneous Mathematical Symbols",
]

POSIX = %w[alnum alpha ascii blank cntrl digit graph lower print punct space upper xdigit word]

def normalize(s) = s.downcase.delete("_ -")

def valid?(name)
  Regexp.new("\\p{#{name}}")
  true
rescue RegexpError
  false
end

def ranges(re)
  out = []
  lo = prev = nil
  (0..0x10FFFF).each do |cp|
    next if SURROGATES.cover?(cp)
    if [cp].pack("U").match?(re)
      lo ||= cp
      prev = cp
    elsif lo
      out << [lo, prev]
      lo = nil
    end
  end
  out << [lo, prev] if lo
  out
end

names = {}
add = lambda do |n|
  key = normalize(n)
  names[key] ||= n if valid?(n)
end

CANDIDATES.each { |n| add.(n) }
EXTRAS.each { |n| add.(n) }
AGES.each { |a| add.("Age=#{a}") }
BLOCKS.each { |b| add.("In_#{b.tr(" ", "_")}") }
letters = ("a".."z").to_a
(2..5).each do |len|
  letters.repeated_permutation(len) { |p| add.(p.join) }
end
warn "#{names.size} names"

sets = {}
by_name = {}
names.each do |key, n|
  rs = ranges(Regexp.new("\\A\\p{#{n}}\\z")).flatten
  by_name[key] = (sets[rs] ||= sets.size)
end
warn "#{sets.size} distinct sets"

puts "// Code generated by testdata/gen/props.rb from Ruby #{RUBY_VERSION} (Unicode #{RbConfig::CONFIG["UNICODE_VERSION"]}); DO NOT EDIT."
puts
puts "package rubyre"
puts
puts "var propertyNames = map[string]int{"
by_name.sort.each { |k, i| puts "\t#{k.inspect}: #{i}," }
puts "}"
puts
puts "var propertySets = [][]rune{"
sets.each_key { |rs| puts "\t{" + rs.map { |c| "0x#{c.to_s(16)}" }.join(",") + "}," }
puts "}"
puts
puts "var generatedPosix = map[string][]rune{"
POSIX.each do |n|
  puts "\t#{n.inspect}: {" + ranges(Regexp.new("\\A[[:#{n}:]]\\z")).flatten.map { |c| "0x#{c.to_s(16)}" }.join(",") + "},"
end
puts "}"
