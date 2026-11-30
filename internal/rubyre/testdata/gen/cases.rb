# Hand-written fixture cases. Loaded by gen.rb; expected results come from Ruby, not from this file.
CASES = []

# c(pattern, input, replacement, o: Regexp options, g: global)
def c(pat, input, repl = '<\0>', o: 0, g: true)
  CASES << { p: pat, o: o, in: input, r: repl, g: g, str: false }
end

# s(pattern, input, replacement): String pattern, matched literally.
def s(pat, input, repl = '<\0>', g: true)
  CASES << { p: pat, o: 0, in: input, r: repl, g: g, str: true }
end

I = 1
X = 2
M = 4

# Literals and escapes
c 'abc', 'xabcabc'
c 'a.c', "abc a\nc a.c"
c 'a.c', "a\nc", o: M
c '\.', 'a.b.c'
c '\t', "a\tb"
c '\n', "a\nb"
c '\x41', 'ABC'
c '\x{41}', 'ABC'
c 'A', 'ABC'
c '\u{41 42}', 'ABAB'
c '\u{41 42}+', 'ABBB'
c '\101', 'ABC'
c '\0', "a\0b"
c '\e', "a\eb"
c '\a', "a\ab"
c '\cA', "a\x01b"
c '\C-a', "a\x01b"
c 'é', 'café é'
c '\xC3\xA9', 'café'
c '\xE9', 'café'
c '\y', 'xyz'
c '\/', 'a/b'
c '\-', 'a-b'
c '{', 'a{b'
c 'a{', 'a{b'
c 'a{,}', 'a{,}b'
c 'a{1', 'a{1'
c 'a{1,2', 'aa{1,2'
c 'x{ 2}', 'x{ 2}'

# Quantifiers
c 'a*', 'baaac'
c 'a+', 'baaac'
c 'a?', 'baaac'
c 'a{2}', 'aaaaa'
c 'a{2,}', 'aaaaa'
c 'a{,2}', 'aaaaa'
c 'a{2,3}', 'aaaaaaa'
c 'a*?', 'aaa'
c 'a+?', 'aaa'
c 'a??', 'aaa'
c 'a{2,3}?', 'aaaaa'
c 'a{2}?', 'aaaaa'
c 'a*+', 'aaab'
c 'a++a', 'aaa'
c 'a?+a', 'a'
c 'a{2}+', 'aaaaa'
c 'a{2,3}+', 'aaaa'
c '(?:ab)*', 'ababab'
c '(?:ab)+?', 'ababab'
c '(?:ab){2}', 'abababab'
c '(a|ab)(c|bcd)(d*)', 'abcd', '[\1|\2|\3]'
c '(a*)*', 'aaab', '[\1]'
c '(a*)+', 'aaab', '[\1]'
c '(a|b)*', 'abab', '[\1]'
c '(a?)*?b', 'aab', '[\1]'
c '(?:a|)*b', 'aab'
c '(?:a*)*b', 'aab'
c 'a**', 'aaa'
c 'a+*', 'aaa'
c 'a+?+', 'aaa'
c '(?:a+)++b', 'aaab'
c '\d{3}-\d{4}', 'call 555-1234 now'
c '.*', "abc\ndef"
c '.*?', 'abc'
c '.+', "abc\ndef"
c '^', "a\nb\n"
c '$', "a\nb\n"
c '\A', "a\nb"
c '\z', "a\nb\n"
c '\Z', "a\nb\n"
c '\Z', "a\nb"
c '^b$', "a\nb\nc"
c '^$', "a\n\nb"
c '\G\d', '123a45'
c '\Ga', 'aaab'
c 'a\z', "a\na"
c '\b', 'ab cd'
c '\B', 'ab cd'
c '\bfoo\b', 'foo food foo'
c '\b', 'aé b'

# Character classes
c '[abc]', 'xaybzc'
c '[^abc]', 'abcxyz'
c '[a-c]', 'abcdef'
c '[a-cx-z]', 'abcxyz'
c '[-a]', 'a-b'
c '[a-]', 'a-b'
c '[a\-z]', 'a-z'
c '[\]]', 'a]b'
c '[]a]', 'a]b'
c '[\^a]', 'a^b'
c '[a^]', 'a^b'
c '[\d]', 'a1b2'
c '[\w]', 'a_1-'
c '[\s]', "a \tb"
c '[\D]', 'a1'
c '[\h]', 'xAf9'
c '[\H]', 'xAf9'
c '[[:alpha:]]', 'aé1_'
c '[[:alnum:]]', 'aé1_'
c '[[:digit:]]', 'a1٣'
c '[[:space:]]', "a   b"
c '[[:upper:]]', 'aAÉé'
c '[[:lower:]]', 'aAÉé'
c '[[:punct:]]', 'a.,;$+<=>^`|~'
c '[[:word:]]', 'aé_-'
c '[[:xdigit:]]', 'afgFG09'
c '[[:cntrl:]]', "a\x01\x7f"
c '[[:blank:]]', "a \tb\n"
c '[[:graph:]]', "a b"
c '[[:print:]]', "a b\x01"
c '[[:ascii:]]', 'aé'
c '[[:^alpha:]]', 'a1b'
c '[^[:alpha:]]', 'a1b'
c '[[:alpha:][:digit:]]', 'a1_'
c '[[:alpha:]-z]', 'a-z'
c '[[:foo:]]', 'abc'
c '[a-z&&[^aeiou]]', 'abcdefghij'
c '[a-z&&[^aeiou]&&[^x-z]]', 'abcxyz'
c '[\w&&[^\d]]', 'a1_2'
c '[a-c[x-z]]', 'abcxyzm'
c '[^a-c[x-z]]', 'abcxyzm'
c '[a[^b]]', 'abc'
c '[\p{L}&&\p{Ll}]', 'aAbB'
c '[A-C]', 'ABCD'
c '[\x41-\x43]', 'ABCD'
c '[\b]', "a\bb"
c '[\n]', "a\nb"
c '[.]', 'a.b'
c '[*+?]', 'a*b+c?'
c '[a-a]', 'aab'
c '[z-a]', 'abc'
c '[]', 'abc'
c '[a', 'abc'
c '[\d-x]', 'a-x1'
c '[a-b-c]', 'a-bc'
c '[é-ü]', 'aéüz'
c '[^é]', 'aé'
c '\d+', 'a12 ٣4'
c '\D+', 'a12b'
c '\w+', 'héllo wörld'
c '\W+', 'a, b'
c '\s+', "a \t\nb c"
c '\S+', 'a b'
c '\h+', 'xyz0aF'
c '\H+', '0aFxyz'
c '\R', "a\r\nb\nc\rd e\u0085f"
c '\R+', "a\r\n\r\nb"
c '\X', "éa"
c '\X+', "éa\r\nb"
c '\X', "🇯🇵🇺🇸"
c '\X', "👨‍👩‍👧x"
c '\X', "각각"
c '\p{Alpha}+', 'aé1'
c '\p{L}+', 'aé1'
c '\p{Lu}', 'aAÉ'
c '\p{Ll}', 'aAÉ'
c '\P{L}', 'a1'
c '\p{^L}', 'a1'
c '\p{Digit}', 'a1'
c '\p{Greek}+', 'aαβγb'
c '\p{Han}+', 'a漢字b'
c '\p{Hiragana}', 'aあb'
c '\p{Emoji}', 'a😀1'
c '\p{Word}+', 'é_-'
c '\p{Alnum}+', 'é1-'
c '\p{Space}', "a b"
c '\p{Punct}', 'a.b'
c '\p{Upper}', 'aAÉ'
c '\p{Any}', 'ab'
c '\p{Foo}', 'ab'
c '\p', 'ab'
c '\p{', 'ab'
c '\p{Sc}', 'a$€'
c '\p{Zs}', "a b "
c '\p{Latin}', 'aéα'
c '\p{Cyrillic}+', 'abвг'
c '\p{Cn}', "a͸b"
c '\p{ASCII}+', 'aé'
c '\p{Alphabetic}', 'a1'
c '\p{Math}', 'a+'
c '\p{In_Basic_Latin}', 'a'

# Groups, backreferences, names
c '(a)(b)(c)', 'abc', '[\3\2\1]'
c '(a)|(b)', 'ab', '[\1|\2]'
c '(?:a)(b)', 'ab', '[\1]'
c '(?<x>a)(?<y>b)', 'ab', '[\k<y>\k<x>]'
c "(?'x'a)(?'y'b)", 'ab', '[\k<y>\k<x>]'
c '(?<x>a)(b)', 'ab', '[\1|\2]'
c '(?<x>a)\k<x>', 'aaa'
c "(?<x>a)\\k'x'", 'aaa'
c '(a)\1', 'aab aa'
c '(a)\1+', 'aaaab'
c '(a+)\1', 'aaaaa'
c '(\w)\1', 'hello wood'
c '(\w+) \1', 'the the cat cat sat'
c '(a)?b\1', 'b ab aba'
c '(a)?\1b', 'ab b'
c '(a)\2(b)', 'aab'
c '\1(a)', 'aa'
c '(a)\k<1>', 'aa'
c '(a)(b)\k<-1>', 'abb'
c '(a)(b)\k<-2>', 'aba'
c '(?<n>a)\k<n>', 'aa'
c '(?<n>a)\1', 'aa'
c '(a)\k<n>', 'aa'
c '\k<n>', 'aa'
c '(?<n>a)|(?<n>b)', 'ab', '[\k<n>]'
c '(?<n>a)(?<n>b)?\k<n>', 'aa ab ab'
c '(?<1>a)', 'a'
c '(?<>a)', 'a'
c '(?<a-b>a)', 'a'
c '(?<é>a)\k<é>', 'aa'
c '(a)\1', 'aA', '<\0>', o: I
c '(a)\1', 'aA', '<\0>', o: I
c '(?<n>ab)\k<n>', 'abAB', '<\0>', o: I
c '(a)\10', "a\x08"
c '(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)\10', 'abcdefghijj'
c '\8', '8'
c '(a', 'a'
c 'a)', 'a'
c '()', 'a'
c '(?:)', 'a'
c '(?#comment)a', 'a'
c 'a(?#x', 'a'
c '(?i)a', 'aA'
c 'a(?i)b', 'aB AB'
c 'a(?i)b|c', 'aB C ac aC'
c '(?i:a)b', 'aB Ab'
c '(?i)a(?-i)b', 'AB Ab'
c '(?i-m:a.)', 'A.', '<\0>', o: M
c '(?m:a.b)', "a\nb"
c '(?x: a b )', 'ab'
c '(?x) a b # comment', 'ab'
c '(?a)\w', 'é a'
c '(?u)\w', 'é a'
c '(?d)\w', 'é a'
c '(?a)[[:alpha:]]', 'é a'
c '(?a)\b', 'é a'
c '(?u)\b', 'é a'
c '(?a)\d', '٣1'
c '(?u)\d', '٣1'
c '(?u)\s', "  "
c '(?z)a', 'a'
c '(?', 'a'
c '(?<', 'a'
c '(?<n', 'a'
c '(?P<n>a)', 'a'

# Lookaround
c 'a(?=b)', 'ab ac'
c 'a(?!b)', 'ab ac'
c '(?<=a)b', 'ab cb'
c '(?<!a)b', 'ab cb'
c '(?<=a|bc)d', 'ad bcd cd'
c '(?<!a|bc)d', 'ad bcd cd'
c '(?<=(?:a|bc))d', 'ad bcd cd'
c '(?<=a(?:b|cd))d', 'abd'
c '(?<=a*)b', 'aab'
c '(?<=a+)b', 'aab'
c '(?<=a{2})b', 'aab ab'
c '(?<=a{1,2})b', 'aab ab'
c '(?<=(a))b', 'ab', '[\1]'
c '(?<!(a))b', 'cb'
c '(?<=(?<x>a))b', 'ab', '[\k<x>]'
c '(?=(a))a', 'a', '[\1]'
c '(?!(a))b', 'b', '[\1]'
c '(?<=\d)(?=(\d{3})+$)', '1234567', ','
c '(?<=\w)(?=(?:\w{3})+\b)', '1234567', ','
c '(?<=^|,)x', 'x,x ,x'
c '(?<=\b)b', 'a b'
c '(?<=\Aa)b', 'ab'
c '(?<=^a)b', "ab\nab"
c '(?<=a$)b', "ab"
c '(?<=é)b', 'éb'
c '(?<=.)b', 'ab'
c '(?<=[ab])c', 'ac bc cc'
c '(?<=x)(?=y)', 'xy'
c '(?<=a)(?<=b)c', 'abc'
c '(?<=ab)(?<!xab)c', 'abc xabc'
c '(?<=\1)a', 'aa'
c '(?<=a)*b', 'aab'
c '(?=a)*b', 'aab'
c '(?=a){2}b', 'aab'
c '(?=a)', 'aa'
c '(?!a)', 'aa'
c '(?<=a)', 'aa'
c 'a(?=b)(?=c)', 'abc'
c '(?=(?=a)a)a', 'a'
c '(?!(?!a))a', 'a'
c '(?<=(?<=a)b)c', 'abc'
c '(?<=ß)a', 'ßa', '<\0>', o: I
c '(?<=ss)a', 'ßa', '<\0>', o: I
c '\w+(?=:)', 'key:value'
c '(?<!\\)"', 'a\"b"c'
c '"(?:[^"\\]|\\.)*"', 'x "a\"b" y "c"'
c '(?<=foo)(?:bar|baz)', 'foobar foobaz xbar'

# Atomic groups
c '(?>a+)b', 'aaab'
c '(?>a+)a', 'aaa'
c '(?>a|ab)c', 'abc'
c '(?>a|ab)(?:c|bd)', 'abd'
c '(?>(a+))b', 'aab', '[\1]'
c '(?>a*)*', 'aa'
c '(?>)', 'a'
c '(?>(?>a))a', 'aa'
c '(a(?>b|bc))d', 'abcd abd'
c '(?>.*)b', 'aab'
c '(?>.*?)b', 'aab'
c '(?>a?)a', 'a'

# Conditionals and other
c '(\()?a(?(1)\))', '(a) a (a'
c '(a)?(?(1)b|c)', 'ab c ac'
c '(?<n>a)?(?(<n>)b|c)', 'ab c'
c "(?<n>a)?(?('n')b|c)", 'ab c'
c '(a)?(?(1)b)', 'ab c'
c '(?(1)a|b|c)', 'a'
c '(?(2)a)', 'a'
c '(a)(?(1)b|c)d', 'abd'
c 'a\Kb', 'ab ab'
c 'foo\Kbar', 'foobar foobaz'
c '\Ka', 'aa'
c 'a\K', 'aa'
c '(?<=a)\Kb', 'ab'
c 'a(?~b)c', 'axyc abc'
c '(?~bc)', 'abcd'
c '(?~abc)', 'xxabcxx'
c '/\*(?~\*/)\*/', 'a /* b */ c /* d */'
c '(?~)', 'abc'
c '(?~a)b', 'xxb'
c '(?<p>\((?:[^()]|\g<p>)*\))', 'a(b(c)d)e (f)'
c '(?<p>\((?:a|\g<p>)\))', '((a)) (a) ((b))'
c '(\d)\g<1>', '12 3'
c '(?<d>\d)\g<d>', '12 3'
c '(?<a>x)\g<a>y', 'xxy'
c '\g<0>', 'a'
c '(?<a>\g<a>)', 'a'
c '(?<a>\g<b>)(?<b>\g<a>)', 'a'
c '(a|b\g<1>c)', 'bbacc'
c '\g<x>', 'a'
c '(?<x>a)\g<x>\k<x>', 'aaa'
c '(a)\g<-1>', 'aa'
c '(a)\g<+1>(b)', 'abb'
c '\A(?<a>|.|(?:(?<b>.)\g<a>\k<b+0>))\z', 'abcba'

# Flags
c 'abc', 'ABC abc', '<\0>', o: I
c '[a-c]+', 'ABCabc', '<\0>', o: I
c '[^a]', 'aA', '<\0>', o: I
c '[^a-z]', 'aA1', '<\0>', o: I
c '\p{Lower}', 'aA', '<\0>', o: I
c '\p{Lu}', 'aA', '<\0>', o: I
c 'ß', 'SS ss ß ẞ', '<\0>', o: I
c 'ss', 'SS ß ẞ', '<\0>', o: I
c 's', 'ß S ſ', '<\0>', o: I
c 's+', 'ßsS', '<\0>', o: I
c 'ß+', 'sssß', '<\0>', o: I
c 'k', "K K", '<\0>', o: I
c 'ǆ', 'Ǆ ǅ', '<\0>', o: I
c 'σ', 'Σ ς', '<\0>', o: I
c 'İ', 'i̇ İ i', '<\0>', o: I
c 'ﬁ', 'fi FI ﬁ', '<\0>', o: I
c 'fi', 'ﬁ FI', '<\0>', o: I
c 'straße', 'STRASSE', '<\0>', o: I
c '[ß]', 'ss ß', '<\0>', o: I
c 'a b', 'ab', '<\0>', o: X
c "a b # c\n d", 'abd', '<\0>', o: X
c 'a\ b', 'a b', '<\0>', o: X
c 'a[ ]b', 'a b', '<\0>', o: X
c 'a\#b', 'a#b', '<\0>', o: X
c 'a#b', 'a', '<\0>', o: X
c 'a +', 'aaa', '<\0>', o: X
c 'a (?# c) b', 'ab', '<\0>', o: X
c 'a.b', "a\nb", '<\0>', o: M | I
c 'A.B', "a\nb", '<\0>', o: M | I | X
c '(?-m:a.b)', "a\nb", '<\0>', o: M
c '(?-i)a', 'A', '<\0>', o: I
c '(?i)a|b', 'A B'
c '(a)|b', 'b', '[\1]'
c 'a|', 'ba'
c '|a', 'ba'
c '||', 'ba'
c '(|a)+', 'aa'
c '(a|)+', 'aa'
c '*a', 'a'
c '+a', 'a'
c '?a', 'a'
c 'a|*', 'a'
c '(*)', 'a'
c '^*', 'a'
c '\b*', 'a'
c '\A+', 'a'
c '(?=a)+', 'a'
c '$*a', 'a'
c 'a{2,1}', 'a'
c 'a{100001}', 'a'
c 'a{100000}', 'a'
c 'a{65536}', 'a'

# Replacement strings
c 'b', 'abc', 'x\0y'
c 'b', 'abc', 'x\&y'
c 'b', 'abc', 'x\`y'
c 'b', 'abc', "x\\'y"
c 'b', 'abc', 'x\\\\y'
c 'b', 'abc', 'x\\y'
c 'b', 'abc', 'x\\'
c 'b', 'abc', 'x\q'
c 'b', 'abc', 'x\é'
c 'b', 'abc', 'x\k'
c 'b', 'abc', 'x\k<'
c 'b', 'abc', 'x\k<n'
c 'b', 'abc', 'x\k<>'
c '(b)', 'abc', 'x\1\2y'
c '(b)', 'abc', 'x\10y'
c '(b)(c)?', 'abc', '[\2]'
c '(?<n>b)', 'abc', '[\k<n>]'
c '(?<n>b)', 'abc', '[\k<m>]'
c '(?<n>b)', 'abc', '[\k<n]'
c '(?<n>b)', 'abc', '[\k<1>]'
c '(?<n>b)', 'abc', '[\1]'
c '(?<n>b)(c)', 'abc', '[\1\2]'
c '(?<n>b)|(?<n>c)', 'abc', '[\k<n>]'
c '(b)', 'abc', '[\k<1>]'
c '(b)', 'abc', '[\k<n>]'
c 'x*', 'abc', '-'
c 'x*', 'abc', '-', g: false
c 'b*', 'abc', '-'
c 'b*', 'abc', '[\0]'
c '', 'abc', '-'
c '', 'aéc', '-'
c '', '', '-'
c '$', 'abc', '!'
c '^', 'abc', '!'
c '^', "a\nb", '!'
c 'a', 'aaa', 'b', g: false
c 'a', 'aaa', 'b'
c 'a|b', 'abab', '<\0>', g: false
c 'é', 'éé', '<\0>'
c '\d', 'a1b2', '\0\0'
c '(\d)(\d)', '12 34', '\2\1'
c '(a)(b)(c)(d)(e)(f)(g)(h)(i)', 'abcdefghi', '\9\8\7\6\5\4\3\2\1'
c 'a', 'a', ''
c 'a', '', 'x'
c 'a', 'aaaa', '\\\\'
c '.', 'a', '\\0'
c '.', 'ab', '\\\\0'
s 'a.c', 'xa.cx a.c', 'X'
s 'a.c', 'abc', 'X'
s 'a.c', 'a.c', 'x\0y'
s 'a.c', 'a.c', 'x\1y'
s 'a.c', 'a.c', 'x\&y'
s 'a.c', 'a.c', 'x\k<a>y'
s 'a.c', 'a.c', 'x\`y'
s 'a.c', 'a.c', "x\\'y"
s 'a.c', 'a.c a.c', 'x', g: false
s '', 'abc', '-'
s '', 'abc', '-', g: false
s '\\d', 'a\\d', 'X'
s '(a)', '(a)', '[\1]'
s 'é', 'caféé', '[\0]'
s 'aa', 'aaaaa', 'b'

# Unicode
c 'é+', 'ééé'
c '.', 'é😀'
c '[^a]', 'é😀'
c '\w', 'é', '<\0>'
c '\W', 'é😀', '<\0>'
c '\p{L}+', 'héllo wörld 世界'
c '[[:alpha:]]+', 'héllo wörld 世界'
c '(?<=é)a', 'éa'
c '\b\w+\b', 'héllo wörld'
c '(?u)\b\w+\b', 'héllo wörld'
c '😀', 'a😀b😀'
c '😀+', '😀😀'
c '[😀-😂]', '😀😁😂😃'
c 'ǆ', 'ǆ', '<\0>', o: I
c "İ", "i", '<\0>', o: I
c '.', "áb"

# Search anchors
c '\Gfoo', 'foofoobar foo'
c '\G', 'abc'
c '\Ga*', 'aab'
c '^a', "a\na"
c 'a$', "a\na"
c '(?<=^)a', "a\na"
c '(?<=\n)a', "a\na"
c '\Aa', "a\na"
c 'a\Z', "a\na\n"
c '\n$', "a\n"
c '$\n', "a\n"
c '\z', ''
c '^', ''
c '$', ''
c '\A\z', ''
c '^$', ''
c '^$', "\n"
