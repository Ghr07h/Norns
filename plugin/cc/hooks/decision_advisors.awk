# Portable recursive JSON parser. Paths encode key lengths to avoid collisions.
{ payload = payload $0 "\n" }
function hex_number(text,    i, digit, value) {
    value = 0
    for (i = 1; i <= length(text); i++) {
        digit = index("0123456789abcdef", tolower(substr(text, i, 1))) - 1
        if (digit < 0) return -1
        value = value * 16 + digit
    }
    return value
}

function utf8(code) {
    if (code < 128) return sprintf("%c", code)
    if (code < 2048) return sprintf("%c%c", 192 + int(code / 64), 128 + code % 64)
    if (code < 65536) return sprintf("%c%c%c", 224 + int(code / 4096), 128 + int(code / 64) % 64, 128 + code % 64)
    return sprintf("%c%c%c%c", 240 + int(code / 262144), 128 + int(code / 4096) % 64, 128 + int(code / 64) % 64, 128 + code % 64)
}

function json_string(text, start,    i, c, esc, value, code, low) {
    json_ok = 0
    if (substr(text, start, 1) != "\"") return ""
    value = ""
    for (i = start + 1; i <= length(text); i++) {
        c = substr(text, i, 1)
        if (c == "\"") {
            json_end = i + 1
            json_ok = 1
            return value
        }
        if (c != "\\") {
            if (c ~ /[[:cntrl:]]/) return ""
            value = value c
            continue
        }
        esc = substr(text, ++i, 1)
        if (esc == "n") value = value "\n"
        else if (esc == "r") value = value "\r"
        else if (esc == "t") value = value "\t"
        else if (esc == "b") value = value sprintf("%c", 8)
        else if (esc == "f") value = value sprintf("%c", 12)
        else if (esc == "\"" || esc == "\\" || esc == "/") value = value esc
        else if (esc == "u") {
            if (i + 4 > length(text)) return ""
            code = hex_number(substr(text, i + 1, 4))
            if (code < 0) return ""
            i += 4
            if (code >= 55296 && code <= 56319) {
                if (substr(text, i + 1, 2) != "\\u") return ""
                low = hex_number(substr(text, i + 3, 4))
                if (length(substr(text, i + 3, 4)) != 4 || low < 56320 || low > 57343) return ""
                code = 65536 + (code - 55296) * 1024 + low - 56320
                i += 6
            } else if (code >= 56320 && code <= 57343) return ""
            value = value utf8(code)
        } else return ""
    }
    return ""
}

function ws() { while (substr(doc,pos,1) ~ /[ \t\r\n]/ && pos<=length(doc)) pos++ }
function child(path,key) {return path "/" length(key) ":" key}
function value(path,depth,    c,key,p,idx,literal) {
    if (depth>64) return 0
    ws(); c=substr(doc,pos,1)
    if (c=="{") {
        types[path]="object"; pos++; ws()
        if(substr(doc,pos,1)=="}"){pos++;return 1}
        while(pos<=length(doc)) {
            key=json_string(doc,pos);if(!json_ok)return 0
            pos=json_end;ws();if(substr(doc,pos++,1)!=":")return 0
            p=child(path,key);if(p in types)return 0
            if(!value(p,depth+1))return 0
            ws();c=substr(doc,pos++,1);if(c=="}")return 1
            if(c!=",")return 0
            ws()
        }
        return 0
    }
    if(c=="[") {
        types[path]="array";pos++;ws();idx=0
        if(substr(doc,pos,1)=="]"){pos++;return 1}
        while(pos<=length(doc)) {
            if(!value(path "#" idx++,depth+1))return 0
            ws();c=substr(doc,pos++,1);if(c=="]")return 1
            if(c!=",")return 0
        }
        return 0
    }
    if(c=="\"") {
        vals[path]=json_string(doc,pos);if(!json_ok)return 0
        types[path]="string";pos=json_end;return 1
    }
    literal=substr(doc,pos)
    if(match(literal,/^(true|false|null)/)) {
        literal=substr(literal,1,RLENGTH);types[path]=literal;pos+=length(literal);return 1
    }
    if(match(literal,/^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?/)) {
        types[path]="number";pos+=RLENGTH;return 1
    }
    return 0
}
function deny(reason) {
    if(reason=="")reason="Norns advisor guard could not validate the request."
    print "{\"hookSpecificOutput\":{\"hookEventName\":\"PreToolUse\",\"permissionDecision\":\"deny\",\"permissionDecisionReason\":\"" reason "\"}}"
    exit
}
function normalize(name) {sub(/^norns:/,"",name);return name}
function decider(name) {return name=="decider" || name ~ /^decider-for-.+$/}

# Conservative shell lexer: one literal command, no expansion, comments, control
# operators, globbing, redirection or newlines. Quoted text remains one argument.
function tokenize(command,    i,c,q,word,started,n,nextc) {
    n=0;word="";q="";started=0
    for(i=1;i<=length(command);i++) {
        c=substr(command,i,1)
        if(c ~ /[[:cntrl:]]/ && c!="\t")return 0
        if(q=="\047") {
            if(c==q)q="";else word=word c
        } else if(q=="\"") {
            if(c==q)q=""
            else if(c=="$" || c=="`")return 0
            else if(c=="\\") {
                nextc=substr(command,++i,1)
                if(nextc=="")return 0
                if(nextc !~ /[\"\\$`]/)word=word "\\"
                word=word nextc
            } else word=word c
        } else {
            if(c==" " || c=="\t") {
                if(started){args[++n]=word;word="";started=0}
            } else if(c=="\047" || c=="\""){q=c;started=1}
            else if(c=="\\") {
                c=substr(command,++i,1)
                if(c=="" || c ~ /[[:cntrl:]]/)return 0
                word=word c;started=1
            } else if(c ~ /[;&|()<>$`*?\[\]{}~#]/)return 0
            else {word=word c;started=1}
        }
    }
    if(q!="")return 0
    if(started)args[++n]=word
    return n
}
function readonly(command,    n,i,group,leaf) {
    n=tokenize(command)
    if(n<1)return 0
    # These utilities only inspect files/directories and write to standard output.
    if(args[1]=="pwd" || args[1]=="ls" || args[1]=="cat" || args[1]=="head" || args[1]=="tail" || args[1]=="wc")return 1
    if(n<2 || args[1]!="norns")return 0
    # Allow built-in queries and the explicit Redteam asset read-only leaves.
    group=args[2];leaf=args[3]
    if(group=="version" || group=="help")return n==2
    if(n<3)return 0
    if(!((group=="workspace" && leaf=="check") ||
         (group=="task" && leaf=="list") ||
         (group=="cognition" && (leaf=="get" || leaf=="meta")) ||
         (group=="exploration" && leaf=="get") ||
         (group=="redteam" && leaf=="asset" && n>=4 && (args[4]=="list" || args[4]=="coverage-rate")) ||
         (group=="progress" && (leaf=="todo-explorations" || leaf=="running-explorations" || leaf=="new-cognitions" || leaf=="new-explorations" || leaf=="quiet-explorations")) ||
         (group=="view" && (leaf=="status" || leaf=="trace"))))return 0
    # View rendering only supports non-executing formats; reject visual/open options.
    for(i=4;i<=n;i++) {
        if(args[i] ~ /^--(open|output|output-dir|output-file)(=|$)/)return 0
        if(args[i] ~ /^--format=/ && args[i]!="--format=md" && args[i]!="--format=json" && args[i]!="--format=yaml")return 0
        if(args[i]=="--format" && args[i+1]!="md" && args[i+1]!="json" && args[i+1]!="yaml")return 0
    }
    return 1
}
END {
    count=0
    while((rc=(getline name < ENVIRON["NORNS_ADVISOR_POLICY"]))>0) {
        if(name !~ /^[A-Za-z0-9_-][A-Za-z0-9_.-]*$/ || name in advisors)deny()
        advisors[name]=1;count++
    }
    if(rc<0 || count==0)deny()
    doc=payload;pos=1
    if(!value("",0))deny()
    ws();if(pos<=length(doc) || types[""]!="object")deny()
    tool=vals[child("","tool_name")]
    caller=normalize(vals[child("","agent_type")])
    input=child("","tool_input")
    if(types[child("","agent_type")]!="" && types[child("","agent_type")]!="null" && types[child("","agent_type")]!="string")deny()
    if(types[child("","tool_name")]!="string" || types[input]!="object")deny()
    if(tool=="Agent") {
        target=normalize(vals[child(input,"subagent_type")])
        if(types[child(input,"subagent_type")]!="string")deny()
        if(decider(caller) && !(target in advisors))deny("Norns advisor policy restricts Decider Agent calls to configured advisors.")
        if((target in advisors) && !decider(caller))deny("Norns advisor policy permits only Decider roles to invoke advisors.")
        if(caller in advisors)deny()
    } else if(tool=="Bash" && (caller in advisors)) {
        commandPath=child(input,"command")
        if(types[commandPath]!="string")deny()
        if(!readonly(vals[commandPath]))deny("Norns advisor policy restricts advisor Bash calls to a single allowlisted Norns query or read-only file inspection command.")
    }
}
